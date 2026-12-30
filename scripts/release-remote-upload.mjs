#!/usr/bin/env node
/**
 * 直传发布：在构建机上执行的“上传/组装”助手。
 *
 * 背景：升版时三平台包（~265MB）、容器包 + compose 升级包（~640MB）都在
 * 220 / 66 / 52 三台构建机上产出。旧流程逐包拉回本机再从本机上传 —— 每个版本
 * 1.1GB 量级的搬运要来回两趟。这里让构建机自己把产物传到最终位置，本机只收
 * 几 KB 的元数据（文件名 / 字节数 / sha256 / build_id / nginx 版本）。
 *
 * 由 scripts/release-direct.mjs 通过 ssh 调用（不手敲）：
 *   node scripts/release-remote-upload.mjs --plan <plan.json|plan.json.gz>
 *   node scripts/release-remote-upload.mjs --plan-b64 <gzip+base64>   # POSIX 免落盘
 *   node scripts/release-remote-upload.mjs --plan-b64-file <file>      # Windows 命令行长度受限，base64 落盘再读
 *
 * 计划里的每个 task：
 *   { action: "gitee",  path }                                  → 传 Gitee Release 附件
 *   { action: "site",   path, subdir, urlPath }                 → scp + sudo install 到官网服务器
 *   { action: "assemble-site", artifactPath, offlineFilename,
 *     subdir, urlPath, envelope }                               → 用签名清单 + 绿色包合成 .upgrade.tar 后同上
 *
 * 输出：stdout 最后一行 `UVP_UPLOAD_RESULT_JSON=<json>`，调用方据此拿元数据。
 * 计划是 gzip 压缩的 JSON；`dryRun: true` 时只读包、算摘要，不上传。
 */
import { spawnSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import {
  closeSync,
  createReadStream,
  existsSync,
  mkdtempSync,
  openSync,
  readFileSync,
  rmSync,
  statSync,
  writeFileSync
} from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { gunzipSync, inflateRawSync } from 'node:zlib';

import { createOfflinePackage } from './sign-upgrade-manifest.mjs';
import { readPackageNginxVersion } from './release-preflight.mjs';

const RESULT_SENTINEL = 'UVP_UPLOAD_RESULT_JSON=';
const GITEE_ATTACHMENT_LIMIT_BYTES = 104_857_600;
const SAFE_FILENAME = /^[A-Za-z0-9][A-Za-z0-9._-]*$/;
const GREEN_PACKAGE = /^uvp-gb28181-(linux|windows)-(amd64|arm64)-.+\.(tar\.gz|zip)$/;

export function expandHome(value) {
  if (typeof value !== 'string' || !value) return value;
  if (value === '~') return os.homedir();
  if (value.startsWith('~/') || value.startsWith('~\\')) return path.join(os.homedir(), value.slice(2));
  return value;
}

export function parsePlanBuffer(raw) {
  const isGzip = raw.length >= 2 && raw[0] === 0x1f && raw[1] === 0x8b;
  const text = (isGzip ? gunzipSync(raw) : raw).toString('utf8');
  const plan = JSON.parse(text);
  if (!plan || !Array.isArray(plan.tasks)) throw new Error('计划缺少 tasks 数组');
  return plan;
}

export function readPlan(planPath) {
  return parsePlanBuffer(readFileSync(planPath));
}

export function readPlanBase64(b64) {
  return parsePlanBuffer(Buffer.from(b64, 'base64'));
}

export function readPlanBase64File(planPath) {
  const text = readFileSync(planPath, 'utf8').trim();
  if (!text) throw new Error(`计划文件为空：${planPath}`);
  return parsePlanBuffer(Buffer.from(text, 'base64'));
}

export async function sha256File(filePath) {
  const hash = createHash('sha256');
  for await (const chunk of createReadStream(filePath)) hash.update(chunk);
  return hash.digest('hex');
}

function statBytes(filePath) {
  const info = statSync(filePath);
  if (!info.isFile()) throw new Error(`不是普通文件：${filePath}`);
  return info.size;
}

/** 找绿色包旁边的 .sha256（Linux 侧叫 <stem>.sha256，Windows 侧叫 <zip>.sha256）。 */
function findShaSidecar(filePath) {
  const filename = path.basename(filePath);
  const stem = filename.replace(/\.(tar\.gz|zip)$/, '');
  const dir = path.dirname(filePath);
  for (const candidate of [`${filename}.sha256`, `${stem}.sha256`]) {
    if (existsSync(path.join(dir, candidate))) return candidate;
  }
  return '';
}

// ---- 从绿色包里读 version.json（不依赖外部 tar/unzip，Windows 也能跑）----

function tarEntryFromBuffer(tar, match) {
  for (let offset = 0; offset + 512 <= tar.length; ) {
    const header = tar.subarray(offset, offset + 512);
    if (header.every((byte) => byte === 0)) break;
    const name = header.subarray(0, 100).toString('utf8').replace(/\0.*$/, '');
    const prefix = header.subarray(345, 500).toString('utf8').replace(/\0.*$/, '');
    const fullName = prefix ? `${prefix}/${name}` : name;
    const sizeField = header.subarray(124, 136).toString('ascii').replace(/\0.*$/, '').trim();
    const size = sizeField ? Number.parseInt(sizeField, 8) || 0 : 0;
    const dataStart = offset + 512;
    if (match(fullName)) return tar.subarray(dataStart, dataStart + size);
    offset = dataStart + Math.ceil(size / 512) * 512;
  }
  return null;
}

function tarGzEntry(buffer, match) {
  return tarEntryFromBuffer(gunzipSync(buffer), match);
}

function zipEntry(buffer, match) {
  let eocd = -1;
  for (let i = buffer.length - 22; i >= Math.max(0, buffer.length - 22 - 65535); i -= 1) {
    if (buffer.readUInt32LE(i) === 0x06054b50) { eocd = i; break; }
  }
  if (eocd < 0) return null;
  const count = buffer.readUInt16LE(eocd + 10);
  let offset = buffer.readUInt32LE(eocd + 16);
  for (let i = 0; i < count && offset + 46 <= buffer.length; i += 1) {
    if (buffer.readUInt32LE(offset) !== 0x02014b50) break;
    const method = buffer.readUInt16LE(offset + 10);
    const compressedSize = buffer.readUInt32LE(offset + 20);
    const nameLength = buffer.readUInt16LE(offset + 28);
    const extraLength = buffer.readUInt16LE(offset + 30);
    const commentLength = buffer.readUInt16LE(offset + 32);
    const localOffset = buffer.readUInt32LE(offset + 42);
    const name = buffer.subarray(offset + 46, offset + 46 + nameLength).toString('utf8');
    if (match(name)) {
      const localNameLength = buffer.readUInt16LE(localOffset + 26);
      const localExtraLength = buffer.readUInt16LE(localOffset + 28);
      const dataStart = localOffset + 30 + localNameLength + localExtraLength;
      const raw = buffer.subarray(dataStart, dataStart + compressedSize);
      return method === 8 ? inflateRawSync(raw) : raw;
    }
    offset += 46 + nameLength + extraLength + commentLength;
  }
  return null;
}

export function readVersionJsonFromPackage(filePath) {
  const buffer = readFileSync(filePath);
  const entry = filePath.endsWith('.zip')
    ? zipEntry(buffer, (name) => /(^|\/)version\.json$/.test(name))
    : tarGzEntry(buffer, (name) => /(^|\/)version\.json$/.test(name));
  if (!entry) throw new Error(`安装包内缺少 version.json：${path.basename(filePath)}`);
  const parsed = JSON.parse(entry.toString('utf8'));
  if (typeof parsed.version !== 'string' || typeof parsed.build_id !== 'string') {
    throw new Error(`安装包 version.json 格式不符：${path.basename(filePath)}`);
  }
  return parsed;
}

// ---- curl -K：令牌不进 argv（与既有云主机补传做法一致）----

function curlConfigValue(value) {
  return String(value).replace(/\\/g, '\\\\').replace(/"/g, '\\"');
}

/**
 * 跑子进程并把 stdout/stderr 落到临时文件再读回。
 * Windows（52）上 OpenSSH 的 ssh.exe / scp.exe 退出后，子进程仍可能握着管道句柄，
 * 用管道 spawnSync 会一直等到超时（实测 52 上 ssh 已输出却卡到 timeout）；
 * 改成文件描述符直写文件，spawnSync 在进程退出时即返回。
 */
function runProcess(cmd, args, { timeout = 0 } = {}) {
  const dir = mkdtempSync(path.join(os.tmpdir(), 'uvp-proc-'));
  const outPath = path.join(dir, 'stdout.txt');
  const errPath = path.join(dir, 'stderr.txt');
  const outFd = openSync(outPath, 'w');
  const errFd = openSync(errPath, 'w');
  try {
    const result = spawnSync(cmd, args, { stdio: ['ignore', outFd, errFd], timeout, windowsHide: true });
    return {
      status: result.status,
      signal: result.signal,
      error: result.error || null,
      stdout: existsSync(outPath) ? readFileSync(outPath, 'utf8') : '',
      stderr: existsSync(errPath) ? readFileSync(errPath, 'utf8') : ''
    };
  } finally {
    try { closeSync(outFd); } catch { /* 已关闭 */ }
    try { closeSync(errFd); } catch { /* 已关闭 */ }
    try { rmSync(dir, { recursive: true, force: true }); } catch { /* 忽略清理失败 */ }
  }
}

function runCurl(args) {
  const result = runProcess('curl', args, { timeout: 30 * 60 * 1000 });
  if (result.error) throw result.error;
  return result;
}

async function listGiteeAttachments({ gitee }) {
  const url = `https://gitee.com/api/v5/repos/${gitee.owner}/${gitee.repo}/releases/${gitee.releaseId}/attach_files?access_token=${encodeURIComponent(gitee.token)}&per_page=100`;
  const res = await fetch(url);
  if (!res.ok) throw new Error(`Gitee 查询附件失败（HTTP ${res.status}）：${(await res.text()).slice(0, 200)}`);
  const data = await res.json();
  return Array.isArray(data) ? data : [];
}

async function deleteGiteeAttachment({ gitee, attachId }) {
  const url = `https://gitee.com/api/v5/repos/${gitee.owner}/${gitee.repo}/releases/${gitee.releaseId}/attach_files/${attachId}?access_token=${encodeURIComponent(gitee.token)}`;
  const res = await fetch(url, { method: 'DELETE' });
  if (!res.ok && res.status !== 204) {
    throw new Error(`Gitee 删除旧附件失败（HTTP ${res.status}）`);
  }
}

async function uploadToGitee({ gitee, filename, filePath, bytes }) {
  if (bytes > GITEE_ATTACHMENT_LIMIT_BYTES) {
    throw new Error(`${filename} 体积 ${bytes} 超过 Gitee 100MiB 单附件上限`);
  }
  const existing = await listGiteeAttachments({ gitee });
  const sameName = existing.find((item) => item.name === filename);
  if (sameName && Number(sameName.size) === bytes) {
    return { skipped: true };
  }
  if (sameName) {
    // 同名但体积不同：旧附件必须先删，免得多带一份吃掉 1GB 配额
    await deleteGiteeAttachment({ gitee, attachId: sameName.id });
  }
  const dir = mkdtempSync(path.join(os.tmpdir(), 'uvp-gitee-upload-'));
  const cfgPath = path.join(dir, 'curl.cfg');
  const bodyPath = path.join(dir, 'body.json');
  try {
    const config = [
      `url = "https://gitee.com/api/v5/repos/${gitee.owner}/${gitee.repo}/releases/${gitee.releaseId}/attach_files"`,
      `form = "access_token=${curlConfigValue(gitee.token)}"`,
      `form = "file=@${curlConfigValue(filePath)}"`,
      `output = "${curlConfigValue(bodyPath)}"`,
      'max-time = 1800',
      'retry = 2',
      'retry-delay = 10'
    ].join('\n');
    writeFileSync(cfgPath, `${config}\n`, { mode: 0o600 });
    const result = runCurl(['-sS', '-K', cfgPath]);
    if (result.status !== 0) {
      throw new Error(`Gitee 上传 ${filename} 失败：${(result.stderr || '').trim().slice(0, 300)}`);
    }
    // 回查附件列表确认落盘（不只看接口返回）
    const after = await listGiteeAttachments({ gitee });
    const hit = after.find((item) => item.name === filename);
    if (!hit || Number(hit.size) !== bytes) {
      throw new Error(`Gitee 上传后校验失败：${filename} 未找到或大小不符`);
    }
    return { skipped: false };
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
}

// ---- 官网服务器：scp 到 /tmp → sudo install → 校验 sha256 与直链 ----

function sshBaseArgs({ site }) {
  const key = expandHome(site.sshKey);
  return [
    '-o', 'StrictHostKeyChecking=no',
    '-o', 'ConnectTimeout=20',
    '-o', 'BatchMode=yes',
    '-i', key
  ];
}

function runRemote(site, remoteCommand) {
  const args = [...sshBaseArgs({ site }), site.server, remoteCommand];
  const result = runProcess('ssh', args, { timeout: 120_000 });
  if (result.error) throw result.error;
  if (result.status !== 0) {
    throw new Error(`ssh ${site.server} 失败（${result.status}）：${(result.stderr || '').trim().slice(0, 300)}`);
  }
  return result.stdout || '';
}

function remoteSha256(site, remoteFinal) {
  try {
    const out = runRemote(site, `sudo -n sha256sum '${remoteFinal}' 2>/dev/null | cut -d' ' -f1 || true`).trim();
    return out.split(/\r?\n/)[0] || '';
  } catch {
    return '';
  }
}

async function verifyPublishedUrl(url, expectedBytes) {
  const res = await fetch(url, { method: 'HEAD', redirect: 'follow' });
  if (!res.ok) throw new Error(`发布后直链不可用（HTTP ${res.status}）：${url}`);
  const length = Number(res.headers.get('content-length'));
  if (!Number.isSafeInteger(length) || length !== expectedBytes) {
    throw new Error(`发布后直链字节数不符（线上 ${res.headers.get('content-length')}，本地 ${expectedBytes}）：${url}`);
  }
}

async function uploadToSite({ site, subdir, urlPath, filename, filePath, bytes, sha256 }) {
  if (!SAFE_FILENAME.test(filename)) throw new Error(`文件名不安全：${filename}`);
  if (!/^(packages|upgrades)$/.test(subdir)) throw new Error(`subdir 无效：${subdir}`);
  if (!/^\/[A-Za-z0-9._/-]*$/.test(site.root)) throw new Error(`site.root 无效：${site.root}`);
  const remoteDir = `${site.root}/shared/${subdir}`;
  const remoteFinal = `${remoteDir}/${filename}`;
  const url = `${site.publicBase || 'https://uvplatform.com'}${urlPath}/${filename}`;
  if (remoteSha256(site, remoteFinal) === sha256) {
    await verifyPublishedUrl(url, bytes);
    return { skipped: true, url };
  }
  const remoteTmp = `/tmp/uvp-release-hosted-${filename}`;
  const scpArgs = [...sshBaseArgs({ site }), '-q', filePath, `${site.server}:${remoteTmp}`];
  const scp = runProcess('scp', scpArgs, { timeout: 30 * 60 * 1000 });
  if (scp.error) throw scp.error;
  if (scp.status !== 0) {
    throw new Error(`scp 到 ${site.server} 失败（${scp.status}）：${(scp.stderr || '').trim().slice(0, 300)}`);
  }
  runRemote(
    site,
    `sudo -n install -m 0644 -o root -g root '${remoteTmp}' '${remoteFinal}' && rm -f '${remoteTmp}'`
  );
  const uploaded = remoteSha256(site, remoteFinal);
  if (uploaded !== sha256) {
    throw new Error(`${filename} 上传后摘要不符（服务器 ${uploaded || '读不到'}，本地 ${sha256}）`);
  }
  await verifyPublishedUrl(url, bytes);
  return { skipped: false, url };
}

// ---- 离线升级包：用本机签好的清单 + 本地绿色包合成后上传 ----

async function assembleOfflinePackage({ task }) {
  const artifactPath = expandHome(task.artifactPath);
  const filename = path.basename(artifactPath);
  if (!SAFE_FILENAME.test(task.offlineFilename)) throw new Error(`离线包文件名不安全：${task.offlineFilename}`);
  const envelope = task.envelope;
  if (!envelope || typeof envelope.payload !== 'string') throw new Error('缺少签名清单 envelope');
  const envelopeBytes = Buffer.from(JSON.stringify(envelope));
  const payload = JSON.parse(Buffer.from(envelope.payload, 'base64').toString('utf8'));
  const matching = (payload.artifacts || []).filter((item) => item.filename === filename);
  if (!matching.length) throw new Error(`签名清单里没有 ${filename} 的制品记录`);
  const bytes = statBytes(artifactPath);
  const sha256 = await sha256File(artifactPath);
  for (const item of matching) {
    if (item.size !== bytes || item.sha256 !== sha256) {
      throw new Error(`绿色包与签名清单不一致：${filename}（包 ${bytes}/${sha256.slice(0, 12)}…，清单 ${item.size}/${String(item.sha256).slice(0, 12)}…）`);
    }
  }
  const tmpDir = mkdtempSync(path.join(os.tmpdir(), 'uvp-offline-'));
  try {
    const outputPath = path.join(tmpDir, task.offlineFilename);
    await createOfflinePackage({
      outputPath,
      envelopeBytes,
      artifact: { filePath: artifactPath, filename, size: bytes, sha256 }
    });
    return {
      outputPath,
      bytes: statBytes(outputPath),
      sha256: await sha256File(outputPath)
    };
  } catch (error) {
    rmSync(tmpDir, { recursive: true, force: true });
    throw error;
  }
}

export async function runPlan(plan, { log = () => {} } = {}) {
  const results = [];
  for (const task of plan.tasks) {
    const action = task.action;
    if (action === 'gitee') {
      const filePath = expandHome(task.path);
      const filename = path.basename(filePath);
      if (!SAFE_FILENAME.test(filename)) throw new Error(`文件名不安全：${filename}`);
      const bytes = statBytes(filePath);
      const sha256 = await sha256File(filePath);
      const meta = {};
      if (GREEN_PACKAGE.test(filename) && /\.(tar\.gz|zip)$/.test(filename)) {
        const info = readVersionJsonFromPackage(filePath);
        meta.version = info.version;
        meta.build_id = info.build_id;
        meta.nginx_version = readPackageNginxVersion(filePath, filename);
        meta.sha256_sidecar = findShaSidecar(filePath);
      }
      if (plan.dryRun) {
        log(`[dry-run] 会传 Gitee：${filename}（${bytes} 字节）`);
        results.push({ id: task.id, action, filename, bytes, sha256, meta, skipped: true, dryRun: true });
        continue;
      }
      const { gitee } = plan;
      if (!gitee?.token || !gitee?.releaseId) throw new Error('计划缺少 gitee 配置（token / releaseId）');
      log(`上传 Gitee：${filename}（${(bytes / 1048576).toFixed(1)} MB）…`);
      const upload = await uploadToGitee({ gitee, filename, filePath, bytes });
      results.push({ id: task.id, action, filename, bytes, sha256, meta, skipped: upload.skipped });
      log(`  ${upload.skipped ? '已存在，跳过' : '完成'} ${filename}`);
      continue;
    }
    if (action === 'site') {
      const filePath = expandHome(task.path);
      const filename = path.basename(filePath);
      const bytes = statBytes(filePath);
      const sha256 = await sha256File(filePath);
      if (plan.dryRun) {
        log(`[dry-run] 会传官网：${filename}（${bytes} 字节）`);
        results.push({ id: task.id, action, filename, bytes, sha256, skipped: true, dryRun: true });
        continue;
      }
      if (!plan.site?.server) throw new Error('计划缺少 site 配置');
      log(`上传官网：${filename}（${(bytes / 1048576).toFixed(1)} MB）…`);
      const upload = await uploadToSite({ site: plan.site, subdir: task.subdir, urlPath: task.urlPath, filename, filePath, bytes, sha256 });
      results.push({ id: task.id, action, filename, bytes, sha256, url: upload.url, skipped: upload.skipped });
      log(`  ${upload.skipped ? '服务器已有同摘要，跳过' : '完成'} ${filename}（直链 200）`);
      continue;
    }
    if (action === 'assemble-site') {
      const filename = task.offlineFilename;
      const built = await assembleOfflinePackage({ task });
      try {
        if (plan.dryRun) {
          log(`[dry-run] 已合成 ${filename}（${built.bytes} 字节），未上传`);
          results.push({ id: task.id, action, filename, bytes: built.bytes, sha256: built.sha256, skipped: true, dryRun: true });
          continue;
        }
        if (!plan.site?.server) throw new Error('计划缺少 site 配置');
        log(`上传官网：${filename}（${(built.bytes / 1048576).toFixed(1)} MB）…`);
        const upload = await uploadToSite({
          site: plan.site,
          subdir: task.subdir || 'upgrades',
          urlPath: task.urlPath || '/upgrades/downloads',
          filename,
          filePath: built.outputPath,
          bytes: built.bytes,
          sha256: built.sha256
        });
        results.push({ id: task.id, action, filename, bytes: built.bytes, sha256: built.sha256, url: upload.url, skipped: upload.skipped });
        log(`  ${upload.skipped ? '服务器已有同摘要，跳过' : '完成'} ${filename}（直链 200）`);
      } finally {
        rmSync(path.dirname(built.outputPath), { recursive: true, force: true });
      }
      continue;
    }
    throw new Error(`未知 action：${action}`);
  }
  return results;
}

async function main() {
  const argv = process.argv.slice(2);
  let planPath = '';
  let planB64 = '';
  let planB64File = '';
  for (let i = 0; i < argv.length; i += 1) {
    if (argv[i] === '--plan') { planPath = argv[i + 1] || ''; i += 1; }
    else if (argv[i] === '--plan-b64') { planB64 = argv[i + 1] || ''; i += 1; }
    else if (argv[i] === '--plan-b64-file') { planB64File = argv[i + 1] || ''; i += 1; }
    else if (argv[i] === '--help' || argv[i] === '-h') {
      console.log('用法: node scripts/release-remote-upload.mjs --plan <plan.json[.gz]> | --plan-b64 <base64> | --plan-b64-file <file>');
      return 0;
    } else {
      console.error(`未知参数：${argv[i]}`);
      return 2;
    }
  }
  if (!planPath && !planB64 && !planB64File) {
    console.error('缺少 --plan / --plan-b64 / --plan-b64-file');
    return 2;
  }
  const plan = planB64File
    ? readPlanBase64File(planB64File)
    : planPath ? readPlan(planPath) : readPlanBase64(planB64);
  const log = (line) => console.log(line);
  const results = await runPlan(plan, { log });
  console.log(`${RESULT_SENTINEL}${JSON.stringify({ ok: true, results })}`);
  return 0;
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main().then((code) => {
    process.exitCode = code;
  }).catch((error) => {
    console.error(error instanceof Error ? error.stack || error.message : String(error));
    process.exitCode = 1;
  });
}
