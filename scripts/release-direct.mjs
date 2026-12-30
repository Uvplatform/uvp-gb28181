#!/usr/bin/env node
/**
 * 直传模式发布：让 220 / 66 / 52 打包机自己把产物传到 Gitee 与官网服务器，
 * 本机只收几 KB 元数据（文件名 / 字节数 / sha256 / build_id / nginx 版本）。
 *
 * 与旧流程（逐包拉回本机再上传）相比：
 *   - 三个绿色包：各打包机自己传 Gitee Release 附件；
 *   - 双架构 docker 离线包 + compose 升级包：220 / 66 自己 scp + sudo install 到官网服务器；
 *   - 三个离线升级包：本机只签清单（几 KB），打包机用本地绿色包 + 清单合成 .upgrade.tar 后直传；
 *   - 本机不再下载 1GB 量级产物，只负责：创建/清理 Gitee Release、签名、预检、
 *     回写官网数据（data/releases.json）、写 release-output/<版本>/remote-artifacts.json。
 *
 * 产物先在打包机上就绪（出包 / 容器包构建仍走各自既有步骤），本脚本只做“上传发布”：
 *   node scripts/release-direct.mjs --version 1.4.0 [--dry-run]
 *   node scripts/release-direct.mjs --version 1.4.0 --dry-run --meta-out /tmp/meta.json
 *
 * 依赖：
 *   - ~/.workbuddy/uvp-release-builders.json 每台构建机增加 `direct` 段：
 *       { "repo": "~/uvp-build", "node": "~/toolchain/node/bin/node",
 *         "outDir": "~/uvp-build/release-output", "siteKey": "~/.ssh/id_ed25519_uvp_site" }
 *   - ~/.workbuddy/uvp-release.env（GITEE_TOKEN）；--dry-run 不需要令牌
 *   - 打包机能 ssh/scp 到官网服务器（各自的 siteKey 公钥已在服务器 authorized_keys）
 */
import { execFile, spawnSync } from 'node:child_process';
import { randomBytes } from 'node:crypto';
import { existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { promisify } from 'node:util';
import { fileURLToPath } from 'node:url';
import { gzipSync } from 'node:zlib';

import {
  HOSTED_EXTRAS,
  PLATFORMS,
  SITE_PUBLIC_BASE,
  SITE_ROOT,
  SITE_SERVER,
  giteeRequest,
  loadCredentials,
  pruneGiteeAttachments,
  resolveRemote,
  updateSiteData
} from './publish-release.mjs';
import { loadBuilders } from './release-env-check.mjs';
import {
  buildReleasePayload,
  readCurrentSequence,
  stripReleaseNotes
} from './build-offline-upgrades.mjs';
import {
  buildSignedManifestFromArtifacts,
  loadEd25519PrivateKey
} from './sign-upgrade-manifest.mjs';

const execFileAsync = promisify(execFile);

const REPO_ROOT = path.resolve(import.meta.dirname, '..');
const OUTPUT_DIR = path.join(REPO_ROOT, 'release-output');
const DEFAULT_CONFIG = process.env.UVP_RELEASE_BUILDERS
  || path.join(os.homedir(), '.workbuddy', 'uvp-release-builders.json');
const DEFAULT_SITE_REPO = '/Users/menglulu/code/uvp/uvplatform-website';
const DEFAULT_UPGRADES_DIR = path.join(DEFAULT_SITE_REPO, 'docs', 'public', 'upgrades');
const DEFAULT_PRIVATE_KEY = path.join(os.homedir(), '.uvp-release-keys', 'uvp-release-v1.pem');
const GITEE_KEEP_DEFAULT = Number.parseInt(process.env.UVP_GITEE_KEEP || '3', 10) || 3;
const RESULT_SENTINEL = 'UVP_UPLOAD_RESULT_JSON=';
const DEFAULT_TIMEOUT_MIN = Number.parseInt(process.env.UVP_DIRECT_TIMEOUT_MIN || '40', 10) || 40;

export function parseArgs(argv) {
  const args = {
    version: '',
    buildId: '',
    notes: '',
    siteRepo: DEFAULT_SITE_REPO,
    siteDir: '',
    config: DEFAULT_CONFIG,
    privateKey: DEFAULT_PRIVATE_KEY,
    keyId: 'uvp-release-v1',
    sequence: '',
    giteeKeep: GITEE_KEEP_DEFAULT,
    metaOut: '',
    timeoutMin: DEFAULT_TIMEOUT_MIN,
    dryRun: false,
    skipPreflight: false,
    skipSite: false,
    offline: false,
    help: false
  };
  for (let i = 0; i < argv.length; i += 1) {
    switch (argv[i]) {
      case '--version': args.version = argv[++i] || ''; break;
      case '--build-id': args.buildId = argv[++i] || ''; break;
      case '--notes': args.notes = argv[++i] || ''; break;
      case '--site-repo': args.siteRepo = argv[++i] || ''; break;
      case '--site-dir': args.siteDir = argv[++i] || ''; break;
      case '--config': args.config = argv[++i] || ''; break;
      case '--private-key': args.privateKey = argv[++i] || ''; break;
      case '--key-id': args.keyId = argv[++i] || ''; break;
      case '--sequence': args.sequence = argv[++i] || ''; break;
      case '--gitee-keep': args.giteeKeep = Number.parseInt(argv[++i], 10); break;
      case '--meta-out': args.metaOut = argv[++i] || ''; break;
      case '--timeout-min': args.timeoutMin = Number.parseInt(argv[++i], 10); break;
      case '--dry-run': args.dryRun = true; break;
      case '--skip-preflight': args.skipPreflight = true; break;
      case '--skip-site': args.skipSite = true; break;
      case '--offline': args.offline = true; break;
      case '-h':
      case '--help': args.help = true; break;
      default: throw new Error(`未知参数：${argv[i]}`);
    }
  }
  return args;
}

export function greenFilename(platform, version) {
  return `uvp-gb28181-${platform}-${version}.${platform === 'windows-amd64' ? 'zip' : 'tar.gz'}`;
}

export function joinRemote(dir, name) {
  const trimmed = String(dir).replace(/[\\/]+$/, '');
  return /^[A-Za-z]:/.test(trimmed) || trimmed.includes('\\') ? `${trimmed}\\${name}` : `${trimmed}/${name}`;
}

/** 把构建机配置整理成发布计划需要的形状（只保留配了 direct 的机器）。 */
export function directBuilders(builders) {
  const list = [];
  for (const builder of builders) {
    const direct = builder.direct;
    if (!direct) continue;
    const platform = direct.platform || builder.role;
    if (!platform) throw new Error(`构建机 ${builder.name} 缺 direct.platform / role`);
    list.push({
      name: builder.name,
      platform,
      exec: builder.exec,
      direct: {
        repo: direct.repo || '',
        node: direct.node || 'node',
        outDir: direct.outDir || '',
        siteKey: direct.siteKey || '~/.ssh/id_ed25519_home_relay'
      }
    });
  }
  return list;
}

function shellQuote(value) {
  return `'${String(value).replace(/'/g, `'\\''`)}'`;
}

/** 把计划（gzip + base64）送到构建机并执行 release-remote-upload.mjs，解析回传的元数据。 */
export async function runRemotePlan(builder, plan, { timeoutMs }) {
  const b64 = gzipSync(Buffer.from(JSON.stringify(plan))).toString('base64');
  const direct = builder.direct;
  const scriptPath = joinRemote(direct.repo, 'scripts/release-remote-upload.mjs');
  const isWindows = /^[A-Za-z]:/.test(direct.repo) || direct.platform === 'windows-amd64';
  const [cmd, ...prefix] = builder.exec;
  const run = async (command, timeout) => {
    try {
      const { stdout } = await execFileAsync(cmd, [...prefix, command], {
        encoding: 'utf8',
        timeout,
        maxBuffer: 16 * 1024 * 1024
      });
      return stdout || '';
    } catch (error) {
      const detail = `${error.stdout || ''}${error.stderr || ''}`.trim().slice(-1200) || error.message;
      throw new Error(`${builder.name} 远端执行失败：${detail}`);
    }
  };

  let stdout;
  if (!isWindows) {
    // POSIX：base64 直接作为参数传给 node，不依赖机器上的 base64 命令（macOS/Linux 参数不同）
    const command = `${direct.node} ${scriptPath} --plan-b64 ${shellQuote(b64)}`;
    stdout = await run(command, timeoutMs);
  } else {
    // Windows：命令行有长度限制，按块把 base64 写入 %TEMP% 下的文本文件，远端解码后再执行
    const tempName = `uvp-plan-${randomBytes(4).toString('hex')}.b64`;
    const writeChunks = [];
    const chunkSize = 3000;
    for (let offset = 0; offset < b64.length; offset += chunkSize) {
      const chunk = b64.slice(offset, offset + chunkSize);
      const op = offset === 0 ? 'WriteAllText' : 'AppendAllText';
      writeChunks.push(`[IO.File]::${op}($p,'${chunk}')`);
    }
    const setup = `$p=Join-Path $env:TEMP ${shellQuote(tempName)}; ${writeChunks.join('; ')}; `;
    const execute = `& ${shellQuote(direct.node)} ${shellQuote(scriptPath)} --plan-b64-file $p; $rc=$LASTEXITCODE; Remove-Item $p -Force -ErrorAction SilentlyContinue; exit $rc`;
    const command = `powershell -NoProfile -ExecutionPolicy Bypass -Command "$ErrorActionPreference='Stop'; ${setup}${execute}"`;
    stdout = await run(command, timeoutMs);
  }
  const line = stdout.split(/\r?\n/).reverse().find((item) => item.startsWith(RESULT_SENTINEL));
  if (!line) throw new Error(`${builder.name} 未返回结果（输出：${stdout.slice(-400)}）`);
  const parsed = JSON.parse(line.slice(RESULT_SENTINEL.length));
  return { results: parsed.results || [], log: stdout };
}

/** 根据构建机 + 版本生成第一轮计划（绿色包上传 Gitee；容器包上传官网）。 */
export function buildRound1Plan(builder, { version, notes, dryRun, gitee, site }) {
  const direct = builder.direct;
  const tasks = [{
    id: `green-${builder.platform}`,
    action: 'gitee',
    path: joinRemote(direct.outDir, greenFilename(builder.platform, version))
  }];
  if (builder.platform.startsWith('linux-')) {
    const arch = builder.platform.split('-')[1];
    tasks.push({
      id: `docker-linux-${arch}`,
      action: 'site',
      subdir: 'packages',
      urlPath: '/downloads/packages',
      path: joinRemote(direct.outDir, `uvp-gb28181-docker-linux-${arch}-${version}.tar.gz`)
    });
    tasks.push({
      id: `compose-linux-${arch}`,
      action: 'site',
      subdir: 'upgrades',
      urlPath: '/upgrades/downloads',
      path: joinRemote(direct.outDir, `uvp-${version}-linux-${arch}-compose.upgrade.tar`)
    });
  }
  const plan = { version, dryRun, site: { ...site, sshKey: direct.siteKey }, tasks };
  if (gitee) plan.gitee = gitee;
  return plan;
}

export function buildRound2Plan(builder, { version, notes, dryRun, site, envelope }) {
  const direct = builder.direct;
  const offlineFilename = `uvp-${version}-${builder.platform}.upgrade.tar`;
  return {
    version,
    dryRun,
    site: { ...site, sshKey: direct.siteKey },
    tasks: [{
      id: `offline-${builder.platform}`,
      action: 'assemble-site',
      artifactPath: joinRemote(direct.outDir, greenFilename(builder.platform, version)),
      offlineFilename,
      subdir: 'upgrades',
      urlPath: '/upgrades/downloads',
      envelope
    }]
  };
}

export function greenDownloadUrl({ owner, repo, version, filename }) {
  return `https://gitee.com/${owner}/${repo}/releases/download/v${version}/${filename}`;
}

/** 校验三平台绿色包元数据一致，返回 build_id / 绿色包元数据表。 */
export function validateGreenMetadata(greenResults, { version, buildId }) {
  if (greenResults.length !== PLATFORMS.length) {
    throw new Error(`绿色包元数据不全：期望 ${PLATFORMS.length} 个，实际 ${greenResults.length} 个`);
  }
  const seen = new Set();
  for (const item of greenResults) {
    const meta = item.meta || {};
    if (meta.version !== version) {
      throw new Error(`${item.filename} 内版本 ${meta.version} 与目标版本 ${version} 不一致`);
    }
    if (!meta.build_id) throw new Error(`${item.filename} 缺少 build_id`);
    seen.add(meta.build_id);
  }
  if (seen.size !== 1) throw new Error(`三平台绿色包 build_id 不一致：${[...seen].join('、')}`);
  const [detected] = [...seen];
  if (buildId && detected !== buildId) {
    throw new Error(`--build-id ${buildId} 与绿色包内的 ${detected} 不一致`);
  }
  return { buildId: detected };
}

/** 预检用的产物清单：绿色包带 nginx 版本，其它带字节数；离线升级包先按已知文件名登记。 */
export function buildPreflightMeta({ version, green, docker, compose }) {
  const files = [];
  for (const item of green) {
    files.push({
      name: item.filename,
      bytes: item.bytes,
      version: item.meta?.version || version,
      nginxVersion: typeof item.meta?.nginx_version === 'string' ? item.meta.nginx_version : ''
    });
    if (typeof item.meta?.sha256_sidecar === 'string' && item.meta.sha256_sidecar) {
      files.push({ name: item.meta.sha256_sidecar, bytes: 0 });
    }
  }
  for (const item of [...docker, ...compose]) {
    files.push({ name: item.filename, bytes: item.bytes });
  }
  for (const platform of PLATFORMS) {
    files.push({ name: `uvp-${version}-${platform.key}.upgrade.tar`, bytes: 0 });
  }
  return { files };
}

/** 本地签发三平台离线升级包的清单（只读元数据，不碰大包）。 */
export function signOfflineManifests({ version, buildId, sequence, notes, privateKey, keyId, green, owner, repo }) {
  const publishedAt = new Date().toISOString().replace(/\.\d{3}Z$/, 'Z');
  const payload = buildReleasePayload({ version, buildId, sequence, notes, publishedAt });
  const result = new Map();
  for (const platform of PLATFORMS) {
    const item = green.find((entry) => entry.id === `green-${platform.key}`);
    if (!item) throw new Error(`缺少 ${platform.key} 的绿色包元数据`);
    const [os, arch] = platform.key.split('-');
    const url = greenDownloadUrl({ owner, repo, version, filename: item.filename });
    const deployments = os === 'linux' ? ['standalone', 'systemd'] : ['standalone'];
    const artifacts = deployments.map((deployment) => ({
      deployment,
      os,
      arch,
      filename: item.filename,
      url,
      size: item.bytes,
      sha256: item.sha256
    }));
    const signed = buildSignedManifestFromArtifacts({ payload, artifacts, privateKey, keyId });
    result.set(platform.key, signed.envelope);
  }
  return result;
}

async function main() {
  loadCredentials();
  const args = parseArgs(process.argv.slice(2));
  if (args.help) {
    console.log('用法: node scripts/release-direct.mjs --version <版本> [--dry-run] [--build-id ID] [--meta-out FILE]');
    console.log('      [--config FILE] [--notes FILE] [--site-repo DIR] [--site-dir DIR] [--private-key FILE]');
    console.log('      [--key-id ID] [--sequence N] [--gitee-keep N] [--skip-preflight] [--skip-site] [--offline]');
    return 0;
  }
  const version = args.version || (existsSync(path.join(REPO_ROOT, 'VERSION'))
    ? readFileSync(path.join(REPO_ROOT, 'VERSION'), 'utf8').trim()
    : '');
  if (!version) throw new Error('缺少 --version（且仓库里没有 VERSION 文件）');
  const notesFile = args.notes ? path.resolve(args.notes) : path.join(REPO_ROOT, 'docs', 'releases', `v${version}.md`);
  if (!existsSync(notesFile)) throw new Error(`找不到升版说明：${notesFile}`);
  const notesText = readFileSync(notesFile, 'utf8').trim();
  const noteBullets = notesText.split('\n').map((line) => line.trim()).filter((line) => line.startsWith('- ')).map((line) => line.slice(2).trim());
  const upgradesDir = args.siteDir ? path.resolve(args.siteDir) : DEFAULT_UPGRADES_DIR;
  const siteRepo = path.resolve(args.siteRepo || DEFAULT_SITE_REPO);
  const metaOut = args.metaOut
    ? path.resolve(args.metaOut)
    : path.join(OUTPUT_DIR, version, 'remote-artifacts.json');
  const timeoutMs = Math.max(1, args.timeoutMin) * 60 * 1000;

  const builders = directBuilders(loadBuilders(args.config));
  const byPlatform = new Map(builders.map((builder) => [builder.platform, builder]));
  for (const platform of PLATFORMS) {
    if (!byPlatform.has(platform.key)) throw new Error(`构建机配置里缺少 ${platform.key} 的 direct 配置`);
  }
  const giteeRepo = resolveRemote('gitee') || { owner: 'Frank-Coding', repo: 'uvp-gb28181' };
  const githubRepo = resolveRemote('origin') || { owner: 'Uvplatform', repo: 'uvp-gb28181' };
  const token = process.env.GITEE_TOKEN || '';
  if (!args.dryRun && !token) throw new Error('缺少 Gitee 令牌 GITEE_TOKEN（可写入 ~/.workbuddy/uvp-release.env）');

  console.log(`直传发布 · 版本 ${version} · 构建机 ${builders.map((b) => `${b.name}(${b.platform})`).join(' / ')}`);

  // ① Gitee Release：先建/复用并清配额，打包机才有地方传附件
  const giteeBase = `https://gitee.com/api/v5/repos/${giteeRepo.owner}/${giteeRepo.repo}`;
  const tag = `v${version}`;
  let releaseId = null;
  let prunedVersions = [];
  if (args.dryRun) {
    console.log('演练：跳过创建 Gitee Release / 清理配额 / 实际上传（只读包、算摘要）');
  } else {
    let release = null;
    try {
      release = await giteeRequest(`${giteeBase}/releases/tags/${tag}?access_token=${token}`);
      console.log(`Gitee Release #${release.id} 已存在，复用`);
    } catch {
      let branch = 'develop';
      try {
        const repoInfo = await giteeRequest(`${giteeBase}?access_token=${token}`);
        if (repoInfo.default_branch) branch = repoInfo.default_branch;
      } catch { /* 用默认分支兜底 */ }
      release = await giteeRequest(`${giteeBase}/releases`, {
        json: { access_token: token, tag_name: tag, name: tag, body: notesText, target_commitish: branch }
      });
      console.log(`已创建 Gitee Release #${release.id}（基于 ${branch}）`);
    }
    releaseId = release.id;
    await giteeRequest(`${giteeBase}/releases/${release.id}`, {
      method: 'PATCH',
      json: { access_token: token, name: tag, body: notesText }
    }).catch(() => { /* 正文更新失败不阻断 */ });
    prunedVersions = await pruneGiteeAttachments({ token, base: giteeBase, keep: args.giteeKeep, dryRun: false });
  }

  // ② 第一轮：绿色包 → Gitee；docker / compose 包 → 官网服务器
  const siteConfig = { server: SITE_SERVER, root: SITE_ROOT, publicBase: SITE_PUBLIC_BASE };
  const giteeConfig = args.dryRun ? null : { owner: giteeRepo.owner, repo: giteeRepo.repo, releaseId, token };
  const round1 = await Promise.all(builders.map(async (builder) => {
    const plan = buildRound1Plan(builder, { version, notes: notesText, dryRun: args.dryRun, gitee: giteeConfig, site: siteConfig });
    console.log(`[${builder.name}] 第一轮：${plan.tasks.map((task) => task.id).join('、')}`);
    const out = await runRemotePlan(builder, plan, { timeoutMs });
    return { builder, results: out.results };
  }));
  const allResults = round1.flatMap((item) => item.results);
  const byId = new Map(allResults.map((item) => [item.id, item]));
  const green = PLATFORMS.map((platform) => {
    const item = byId.get(`green-${platform.key}`);
    if (!item) throw new Error(`缺少绿色包元数据：${platform.key}`);
    return item;
  });
  const { buildId } = validateGreenMetadata(green, { version, buildId: args.buildId });
  console.log(`三平台 build_id 一致：${buildId}`);

  const docker = ['amd64', 'arm64'].map((arch) => {
    const item = byId.get(`docker-linux-${arch}`);
    if (!item) throw new Error(`缺少 docker-linux-${arch} 元数据`);
    return item;
  });
  const compose = ['amd64', 'arm64'].map((arch) => {
    const item = byId.get(`compose-linux-${arch}`);
    if (!item) throw new Error(`缺少 compose-linux-${arch} 元数据`);
    return item;
  });

  // ③ 预检：用元数据代替本机大文件（含 ZLM 新鲜度 / schema 基线 / 分支基线 / nginx 版本 / 体积）
  if (!args.skipPreflight) {
    const preflightMeta = buildPreflightMeta({ version, green, docker, compose });
    const tmpDir = mkdtempSync(path.join(os.tmpdir(), 'uvp-direct-preflight-'));
    try {
      const metaPath = path.join(tmpDir, 'preflight-meta.json');
      writeFileSync(metaPath, JSON.stringify(preflightMeta, null, 2));
      console.log('\n--- 发版预检（元数据模式）---');
      const preflight = spawnSync(process.execPath, [
        path.join(REPO_ROOT, 'scripts', 'release-preflight.mjs'),
        '--version', version,
        '--meta', metaPath,
        ...(args.offline ? ['--offline'] : [])
      ], { stdio: 'inherit' });
      if (preflight.status !== 0) throw new Error('发版预检未通过，按上面 ⛔ 项修正后再跑');
    } finally {
      try { spawnSync('rm', ['-rf', tmpDir]); } catch { /* 忽略清理失败 */ }
    }
  }

  // ④ 本机签离线升级包清单，再让打包机合成 .upgrade.tar 并直传官网
  const sequence = args.sequence
    ? Number.parseInt(args.sequence, 10)
    : (() => {
        const current = readCurrentSequence(upgradesDir);
        if (!current) throw new Error(`读不到官网通道指针 sequence（${upgradesDir}），请显式传 --sequence`);
        return current + 1;
      })();
  if (!Number.isSafeInteger(sequence) || sequence < 1) throw new Error('--sequence 必须是正整数');
  const privateKey = loadEd25519PrivateKey(readFileSync(args.privateKey, 'utf8'));
  const envelopes = signOfflineManifests({
    version,
    buildId,
    sequence,
    notes: stripReleaseNotes(notesText),
    privateKey,
    keyId: args.keyId,
    green,
    owner: giteeRepo.owner,
    repo: giteeRepo.repo
  });
  console.log(`\n已签三平台离线升级包清单（sequence ${sequence}）`);

  const round2 = await Promise.all(PLATFORMS.map(async (platform) => {
    const builder = byPlatform.get(platform.key);
    if (args.dryRun) {
      // 演练也要确认打包机能用本地绿色包 + 清单合成（不上传）
    }
    const plan = buildRound2Plan(builder, {
      version,
      notes: notesText,
      dryRun: args.dryRun,
      site: siteConfig,
      envelope: envelopes.get(platform.key)
    });
    console.log(`[${builder.name}] 第二轮：${plan.tasks.map((task) => task.id).join('、')}`);
    const out = await runRemotePlan(builder, plan, { timeoutMs });
    return { platform: platform.key, result: out.results[0] };
  }));
  const offlineById = new Map(round2.map((item) => [item.platform, item.result]));
  const offline = PLATFORMS.map((platform) => {
    const item = offlineById.get(platform.key);
    if (!item) throw new Error(`缺少离线升级包元数据：${platform.key}`);
    return item;
  });

  // ⑤ 校验直链 + 回写官网数据
  const targets = PLATFORMS.map((platform) => {
    const item = green.find((entry) => entry.id === `green-${platform.key}`);
    return {
      ...platform,
      filename: item.filename,
      bytes: item.bytes,
      sha256: item.sha256,
      sizeMB: `${(item.bytes / 1048576).toFixed(1)} MB`
    };
  });
  const urls = {};
  for (const target of targets) {
    urls[target.key] = greenDownloadUrl({ owner: giteeRepo.owner, repo: giteeRepo.repo, version, filename: target.filename });
  }
  const byFilename = new Map([...allResults, ...offline.map((item) => ({ ...item }))].map((item) => [item.filename, item]));
  const hosted = HOSTED_EXTRAS.map((extra) => {
    const filename = extra.filename(version);
    const item = byFilename.get(filename);
    if (!item) throw new Error(`缺少官网自托管产物元数据：${filename}`);
    return {
      ...extra,
      filename,
      bytes: item.bytes,
      sha256: item.sha256,
      url: `${SITE_PUBLIC_BASE}${extra.urlPath}/${filename}`,
      sizeMB: `${(item.bytes / 1048576).toFixed(1)} MB`
    };
  });

  if (!args.skipSite) {
    updateSiteData({
      siteRepo,
      version,
      host: 'gitee',
      targets,
      urls,
      hosted,
      noteBullets,
      repointVersions: [],
      githubRepo,
      dryRun: args.dryRun
    });
    if (prunedVersions.length) {
      console.log(`  ⚠ Gitee 已清理 ${prunedVersions.join(' / ')} 的旧附件，未把官网旧直链改指 GitHub（GitHub 渠道暂停）`);
    }
  }

  // ⑥ 元数据落盘：给 publish-upgrade-channel --meta 与下次核对用
  const artifacts = {
    green: PLATFORMS.map((platform) => {
      const item = green.find((entry) => entry.id === `green-${platform.key}`);
      const [os, arch] = platform.key.split('-');
      return {
        platform: platform.key,
        os,
        arch,
        filename: item.filename,
        bytes: item.bytes,
        sha256: item.sha256,
        version: item.meta?.version,
        build_id: item.meta?.build_id,
        nginx_version: item.meta?.nginx_version,
        url: urls[platform.key]
      };
    }),
    docker: docker.map((item) => ({ filename: item.filename, bytes: item.bytes, sha256: item.sha256, url: item.url })),
    compose: compose.map((item) => ({ filename: item.filename, bytes: item.bytes, sha256: item.sha256, url: item.url })),
    offline: offline.map((item) => ({ filename: item.filename, bytes: item.bytes, sha256: item.sha256, url: item.url }))
  };
  if (!args.dryRun || args.metaOut) {
    mkdirSync(path.dirname(metaOut), { recursive: true });
    writeFileSync(metaOut, `${JSON.stringify({
      schema: 1,
      version,
      build_id: buildId,
      generated_at: new Date().toISOString(),
      gitee: { owner: giteeRepo.owner, repo: giteeRepo.repo, tag, release_id: releaseId },
      artifacts
    }, null, 2)}\n`);
    console.log(`\n元数据已写入：${metaOut}`);
  }

  console.log(`\n${args.dryRun ? '直传发布演练完成（未上传、未写官网数据）。' : '直传发布完成。'}`);
  return 0;
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main().then((code) => {
    process.exitCode = code;
  }).catch((error) => {
    console.error(`\n直传发布中止：${error.message}`);
    process.exitCode = 1;
  });
}
