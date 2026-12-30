// 直传发布链路（打包机自己上传、本机只收元数据）的纯函数测试。
import assert from 'node:assert/strict';
import { createHash, generateKeyPairSync, verify } from 'node:crypto';
import { mkdtempSync, readFileSync, rmSync, statSync, writeFileSync } from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { deflateRawSync, gzipSync } from 'node:zlib';

import {
  buildPreflightMeta,
  buildRound1Plan,
  buildRound2Plan,
  directBuilders,
  greenFilename,
  joinRemote,
  parseArgs,
  signOfflineManifests,
  validateGreenMetadata
} from './release-direct.mjs';
import {
  expandHome,
  parsePlanBuffer,
  readPlanBase64File,
  readVersionJsonFromPackage,
  runPlan
} from './release-remote-upload.mjs';
import { loadEd25519PrivateKey } from './sign-upgrade-manifest.mjs';
import { filesFromMeta } from './release-preflight.mjs';

const VERSION = '9.9.9';

function makeTarGz(entries) {
  const parts = [];
  for (const { name, data } of entries) {
    const header = Buffer.alloc(512, 0);
    header.write(name, 0, 'utf8');
    header.write(`${data.length.toString(8).padStart(11, '0')}\0`, 124, 'ascii');
    header.write('0', 156, 'ascii');
    parts.push(header, data, Buffer.alloc((512 - (data.length % 512)) % 512, 0));
  }
  parts.push(Buffer.alloc(1024, 0));
  return gzipSync(Buffer.concat(parts));
}

function makeZip(entries) {
  const locals = [];
  const centrals = [];
  let offset = 0;
  for (const { name, data } of entries) {
    const compressed = deflateRawSync(data);
    const nameBuf = Buffer.from(name, 'utf8');
    const local = Buffer.alloc(30);
    local.writeUInt32LE(0x04034b50, 0);
    local.writeUInt16LE(8, 8);
    local.writeUInt32LE(compressed.length, 18);
    local.writeUInt32LE(data.length, 22);
    local.writeUInt16LE(nameBuf.length, 26);
    const central = Buffer.alloc(46);
    central.writeUInt32LE(0x02014b50, 0);
    central.writeUInt16LE(8, 10);
    central.writeUInt32LE(compressed.length, 20);
    central.writeUInt32LE(data.length, 24);
    central.writeUInt16LE(nameBuf.length, 28);
    central.writeUInt32LE(offset, 42);
    locals.push(local, nameBuf, compressed);
    centrals.push(central, nameBuf);
    offset += local.length + nameBuf.length + compressed.length;
  }
  const localPart = Buffer.concat(locals);
  const centralPart = Buffer.concat(centrals);
  const eocd = Buffer.alloc(22);
  eocd.writeUInt32LE(0x06054b50, 0);
  eocd.writeUInt16LE(entries.length, 8);
  eocd.writeUInt16LE(entries.length, 10);
  eocd.writeUInt32LE(centralPart.length, 12);
  eocd.writeUInt32LE(localPart.length, 16);
  return Buffer.concat([localPart, centralPart, eocd]);
}

function fakeGreen(platform, buildId = '9.9.9-abc12345') {
  return {
    id: `green-${platform}`,
    filename: greenFilename(platform, VERSION),
    bytes: 1000,
    sha256: 'a'.repeat(64),
    meta: { version: VERSION, build_id: buildId, nginx_version: '1.30.9' }
  };
}

test('产物名与远端路径拼接：POSIX / Windows 都不会写出怪路径', () => {
  assert.equal(greenFilename('linux-amd64', VERSION), 'uvp-gb28181-linux-amd64-9.9.9.tar.gz');
  assert.equal(greenFilename('windows-amd64', VERSION), 'uvp-gb28181-windows-amd64-9.9.9.zip');
  assert.equal(joinRemote('~/uvp-build/release-output/', 'a.tar.gz'), '~/uvp-build/release-output/a.tar.gz');
  assert.equal(joinRemote('D:\\uvp-gb28181-build\\out\\', 'a.zip'), 'D:\\uvp-gb28181-build\\out\\a.zip');
});

test('directBuilders 只收配置了 direct 的机器，platform 缺省取 role', () => {
  const list = directBuilders([
    { name: 'dev-220', role: 'linux-amd64', exec: ['sh', '-c'], direct: { repo: '~/uvp-build', node: 'node', outDir: '~/out', siteKey: '~/k' } },
    { name: 'other', role: 'x', exec: [] },
    { name: 'win', role: 'windows-amd64', exec: ['x'], direct: { repo: 'D:\\r', outDir: 'D:\\o' } }
  ]);
  assert.deepEqual(list.map((item) => `${item.name}:${item.platform}`), ['dev-220:linux-amd64', 'win:windows-amd64']);
  assert.equal(list[1].direct.siteKey, '~/.ssh/id_ed25519_home_relay');
});

test('第一轮计划：Linux 传绿色包 + docker + compose，Windows 只传绿色包', () => {
  const linux = {
    name: 'dev-220', platform: 'linux-amd64', exec: [],
    direct: { repo: '~/uvp-build', node: '~/n', outDir: '~/uvp-build/release-output', siteKey: '~/.ssh/k' }
  };
  const win = {
    name: 'win', platform: 'windows-amd64', exec: [],
    direct: { repo: 'D:\\r', node: 'node.exe', outDir: 'D:\\o', siteKey: '~/.ssh/k2' }
  };
  const site = { server: 'ubuntu@example.test', root: '/srv/site', publicBase: 'https://u.test' };
  const plan = buildRound1Plan(linux, { version: VERSION, notes: '', dryRun: true, gitee: null, site });
  assert.deepEqual(plan.tasks.map((task) => task.id), ['green-linux-amd64', 'docker-linux-amd64', 'compose-linux-amd64']);
  assert.equal(plan.tasks[1].action, 'site');
  assert.equal(plan.tasks[1].subdir, 'packages');
  assert.equal(plan.tasks[2].subdir, 'upgrades');
  assert.equal(plan.gitee, undefined);
  assert.equal(plan.site.sshKey, '~/.ssh/k');

  const winPlan = buildRound1Plan(win, { version: VERSION, notes: '', dryRun: false, gitee: { owner: 'o', repo: 'r', releaseId: 1, token: 't' }, site });
  assert.equal(winPlan.tasks.length, 1);
  assert.deepEqual(winPlan.tasks[0], { id: 'green-windows-amd64', action: 'gitee', path: 'D:\\o\\uvp-gb28181-windows-amd64-9.9.9.zip' });
});

test('第二轮计划：用本地绿色包 + 签名清单合成离线包并传 upgrades', () => {
  const builder = {
    name: 'hub-66', platform: 'linux-arm64', exec: [],
    direct: { repo: '~/uvp-build-arm64', node: 'node', outDir: '~/uvp-build-arm64/release-output', siteKey: '~/k' }
  };
  const envelope = { payload: 'e30=', signatures: [] };
  const plan = buildRound2Plan(builder, { version: VERSION, notes: '', dryRun: false, site: { server: 's' }, envelope });
  assert.equal(plan.tasks.length, 1);
  assert.equal(plan.tasks[0].action, 'assemble-site');
  assert.equal(plan.tasks[0].offlineFilename, 'uvp-9.9.9-linux-arm64.upgrade.tar');
  assert.equal(plan.tasks[0].artifactPath, '~/uvp-build-arm64/release-output/uvp-gb28181-linux-arm64-9.9.9.tar.gz');
  assert.deepEqual(plan.tasks[0].envelope, envelope);
});

test('绿色包元数据：版本/build_id 必须三平台一致，--build-id 可校验', () => {
  const green = ['linux-amd64', 'linux-arm64', 'windows-amd64'].map((platform) => fakeGreen(platform));
  assert.deepEqual(validateGreenMetadata(green, { version: VERSION }), { buildId: '9.9.9-abc12345' });
  assert.throws(() => validateGreenMetadata(green, { version: VERSION, buildId: 'other' }), /不一致/);

  const wrongVersion = [...green];
  wrongVersion[2] = { ...green[2], meta: { ...green[2].meta, version: '1.0.0' } };
  assert.throws(() => validateGreenMetadata(wrongVersion, { version: VERSION }), /版本/);

  const mixedBuild = [...green];
  mixedBuild[1] = fakeGreen('linux-arm64', '9.9.9-ffffffff');
  assert.throws(() => validateGreenMetadata(mixedBuild, { version: VERSION }), /build_id 不一致/);

  assert.throws(() => validateGreenMetadata(green.slice(0, 2), { version: VERSION }), /不全/);
});

test('预检元数据：绿色包带 nginx 版本，离线升级包名单预先登记', () => {
  const green = ['linux-amd64', 'linux-arm64', 'windows-amd64'].map((platform) => fakeGreen(platform));
  green[0].meta.sha256_sidecar = `uvp-gb28181-linux-amd64-${VERSION}.sha256`;
  const docker = [{ filename: 'docker-a', bytes: 10 }, { filename: 'docker-b', bytes: 20 }];
  const compose = [{ filename: 'compose-a', bytes: 30 }, { filename: 'compose-b', bytes: 40 }];
  const meta = buildPreflightMeta({ version: VERSION, green, docker, compose });
  const names = meta.files.map((file) => file.name);
  assert.ok(names.includes(greenFilename('linux-amd64', VERSION)));
  assert.ok(names.includes(`uvp-gb28181-linux-amd64-${VERSION}.sha256`), '打包机回传的 sidecar 要带给预检');
  assert.ok(!names.some((name) => name.endsWith('.zip.sha256')), '没有 sidecar 的包不凭空补');
  assert.ok(names.includes('uvp-9.9.9-linux-amd64.upgrade.tar'));
  assert.ok(names.includes('uvp-9.9.9-windows-amd64.upgrade.tar'));
  const greenEntry = meta.files.find((file) => file.name === greenFilename('linux-amd64', VERSION));
  assert.equal(greenEntry.nginxVersion, '1.30.9');
  assert.equal(greenEntry.version, VERSION);

  // 元数据能直接被预检读回（同名同字节）
  const dir = mkdtempSync(path.join(os.tmpdir(), 'uvp-meta-'));
  try {
    const metaPath = path.join(dir, 'meta.json');
    writeFileSync(metaPath, JSON.stringify(meta));
    const files = filesFromMeta(metaPath, VERSION);
    assert.equal(files.length, meta.files.length);
    assert.equal(files.find((file) => file.name === greenFilename('linux-amd64', VERSION)).nginxVersion, '1.30.9');
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test('离线升级包清单：只凭元数据签出与正式流程同结构的签名清单', () => {
  const { privateKey, publicKey } = generateKeyPairSync('ed25519');
  const pem = privateKey.export({ format: 'pem', type: 'pkcs8' });
  const green = ['linux-amd64', 'linux-arm64', 'windows-amd64'].map((platform) => fakeGreen(platform));
  const envelopes = signOfflineManifests({
    version: VERSION,
    buildId: '9.9.9-abc12345',
    sequence: 41,
    notes: '- 新增：测试',
    privateKey: loadEd25519PrivateKey(pem),
    keyId: 'test-key',
    green,
    owner: 'o',
    repo: 'r'
  });
  assert.equal(envelopes.size, 3);
  const envelope = envelopes.get('linux-amd64');
  const payloadBytes = Buffer.from(envelope.payload, 'base64');
  const signature = Buffer.from(envelope.signatures[0].signature, 'base64');
  assert.ok(verify(null, payloadBytes, publicKey, signature));
  assert.equal(envelope.signatures[0].key_id, 'test-key');
  const payload = JSON.parse(payloadBytes.toString('utf8'));
  assert.equal(payload.sequence, 41);
  assert.equal(payload.build_id, '9.9.9-abc12345');
  assert.equal(payload.release_notes, '- 新增：测试');
  // Linux = standalone + systemd 两条记录；Windows = standalone 一条
  assert.deepEqual(payload.artifacts.map((item) => `${item.deployment}/${item.os}/${item.arch}`), [
    'standalone/linux/amd64', 'systemd/linux/amd64'
  ]);
  assert.equal(payload.artifacts[0].url, 'https://gitee.com/o/r/releases/download/v9.9.9/uvp-gb28181-linux-amd64-9.9.9.tar.gz');
  assert.equal(payload.artifacts[0].sha256, 'a'.repeat(64));
  const winPayload = JSON.parse(Buffer.from(envelopes.get('windows-amd64').payload, 'base64').toString('utf8'));
  assert.deepEqual(winPayload.artifacts.map((item) => `${item.deployment}/${item.os}/${item.arch}`), ['standalone/windows/amd64']);
});

test('远端脚本：能从 tar.gz / zip 绿色包里读出 version.json 与 nginx 版本', () => {
  const dir = mkdtempSync(path.join(os.tmpdir(), 'uvp-pkg-'));
  try {
    const versionJson = Buffer.from(JSON.stringify({ name: 'uvp-gb28181', version: VERSION, build_id: '9.9.9-abc12345' }));
    const nginx = Buffer.from('\0nginx/1.30.9\0');
    const tarPath = path.join(dir, `uvp-gb28181-linux-amd64-${VERSION}.tar.gz`);
    writeFileSync(tarPath, makeTarGz([
      { name: 'uvp-gb28181/version.json', data: versionJson },
      { name: 'uvp-gb28181/vendor/nginx/sbin/nginx', data: nginx }
    ]));
    const zipPath = path.join(dir, `uvp-gb28181-windows-amd64-${VERSION}.zip`);
    writeFileSync(zipPath, makeZip([
      { name: 'uvp-gb28181/version.json', data: versionJson },
      { name: 'uvp-gb28181/vendor/nginx/nginx.exe', data: nginx }
    ]));
    for (const file of [tarPath, zipPath]) {
      const info = readVersionJsonFromPackage(file);
      assert.equal(info.version, VERSION);
      assert.equal(info.build_id, '9.9.9-abc12345');
    }
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test('远端脚本：计划支持 gzip/明文两种传输格式', () => {
  const plan = { version: VERSION, tasks: [{ id: 'x', action: 'gitee', path: '/a' }] };
  const viaGzip = parsePlanBuffer(gzipSync(Buffer.from(JSON.stringify(plan))));
  const viaPlain = parsePlanBuffer(Buffer.from(JSON.stringify(plan)));
  assert.deepEqual(viaGzip, plan);
  assert.deepEqual(viaPlain, plan);
  assert.throws(() => parsePlanBuffer(Buffer.from('{"noTasks":true}')), /tasks/);
});

test('远端脚本：Windows 传过来的 base64 文本文件也能解出计划', () => {
  const dir = mkdtempSync(path.join(os.tmpdir(), 'uvp-remote-b64-'));
  try {
    const plan = { version: VERSION, dryRun: true, tasks: [{ id: 'x', action: 'gitee', path: '/tmp/x' }] };
    const file = path.join(dir, 'plan.b64');
    writeFileSync(file, gzipSync(Buffer.from(JSON.stringify(plan))).toString('base64'));
    assert.deepEqual(readPlanBase64File(file), plan);
    assert.throws(() => readPlanBase64File(path.join(dir, 'missing.b64')));
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test('远端脚本：dry-run 只读包算元数据，不碰网络（gitee/site/assemble-site）', async () => {
  const dir = mkdtempSync(path.join(os.tmpdir(), 'uvp-remote-dry-'));
  try {
    const versionJson = Buffer.from(JSON.stringify({ name: 'uvp-gb28181', version: VERSION, build_id: '9.9.9-abc12345' }));
    const nginx = Buffer.from('\0nginx/1.30.9\0');
    const greenPath = path.join(dir, `uvp-gb28181-linux-amd64-${VERSION}.tar.gz`);
    writeFileSync(greenPath, makeTarGz([
      { name: 'uvp-gb28181/version.json', data: versionJson },
      { name: 'uvp-gb28181/vendor/nginx/sbin/nginx', data: nginx }
    ]));
    const sidecarName = `uvp-gb28181-linux-amd64-${VERSION}.sha256`;
    writeFileSync(path.join(dir, sidecarName), '00  uvp-gb28181-linux-amd64-9.9.9.tar.gz\n');
    const dockerPath = path.join(dir, 'docker.tar.gz');
    writeFileSync(dockerPath, Buffer.from('docker-level-file'));

    // 用真实 sha256 造一份签名清单，验证 assemble-site 干跑也会合成 tar
    const sha = createHash('sha256').update(readFileSync(greenPath)).digest('hex');
    const size = statSync(greenPath).size;
    const payload = {
      schema_version: 1, channel: 'stable', sequence: 1, release_id: VERSION, version: VERSION,
      build_id: '9.9.9-abc12345', published_at: '2026-01-01T00:00:00Z', min_updater_protocol: 1,
      artifacts: [{ deployment: 'standalone', os: 'linux', arch: 'amd64', filename: path.basename(greenPath), url: 'https://e.test/x', size, sha256: sha }]
    };
    const envelope = { payload: Buffer.from(JSON.stringify(payload)).toString('base64'), signatures: [] };

    const results = await runPlan({
      version: VERSION,
      dryRun: true,
      tasks: [
        { id: 'green-linux-amd64', action: 'gitee', path: greenPath },
        { id: 'docker-linux-amd64', action: 'site', subdir: 'packages', urlPath: '/downloads/packages', path: dockerPath },
        {
          id: 'offline-linux-amd64', action: 'assemble-site',
          artifactPath: greenPath, offlineFilename: `uvp-${VERSION}-linux-amd64.upgrade.tar`,
          subdir: 'upgrades', urlPath: '/upgrades/downloads', envelope
        }
      ]
    });
    assert.equal(results.length, 3);
    const greenResult = results[0];
    assert.deepEqual(greenResult.meta, {
      version: VERSION, build_id: '9.9.9-abc12345', nginx_version: '1.30.9', sha256_sidecar: sidecarName
    });
    assert.equal(greenResult.sha256, sha);
    assert.equal(greenResult.dryRun, true);
    const offlineResult = results[2];
    assert.ok(offlineResult.bytes > size);
    assert.match(offlineResult.sha256, /^[a-f0-9]{64}$/);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test('远端脚本：清单里的 sha256 与本地绿色包不符时必须拒绝合成', async () => {
  const dir = mkdtempSync(path.join(os.tmpdir(), 'uvp-remote-bad-'));
  try {
    const greenPath = path.join(dir, `uvp-gb28181-linux-amd64-${VERSION}.tar.gz`);
    writeFileSync(greenPath, makeTarGz([{ name: 'uvp-gb28181/version.json', data: Buffer.from('{"version":"9.9.9","build_id":"x"}') }]));
    const payload = {
      schema_version: 1, channel: 'stable', sequence: 1, release_id: VERSION, version: VERSION,
      build_id: 'x', published_at: '2026-01-01T00:00:00Z', min_updater_protocol: 1,
      artifacts: [{
        deployment: 'standalone', os: 'linux', arch: 'amd64', filename: path.basename(greenPath),
        url: 'https://e.test/x', size: 1, sha256: 'b'.repeat(64)
      }]
    };
    await assert.rejects(() => runPlan({
      version: VERSION, dryRun: true,
      tasks: [{
        id: 'offline', action: 'assemble-site', artifactPath: greenPath,
        offlineFilename: `uvp-${VERSION}-linux-amd64.upgrade.tar`,
        envelope: { payload: Buffer.from(JSON.stringify(payload)).toString('base64'), signatures: [] }
      }]
    }), /签名清单不一致/);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test('~ 展开在 POSIX 与 Windows 风格路径下都可用', () => {
  assert.ok(!expandHome('~/x').startsWith('~'));
  assert.ok(expandHome('/abs/path') === '/abs/path');
  assert.equal(expandHome(''), '');
});

test('CLI 参数解析：默认值与独立参数', () => {
  const args = parseArgs(['--version', '9.9.9', '--dry-run', '--meta-out', '/tmp/m.json']);
  assert.equal(args.version, '9.9.9');
  assert.equal(args.dryRun, true);
  assert.equal(args.metaOut, '/tmp/m.json');
  assert.equal(args.skipPreflight, false);
  assert.throws(() => parseArgs(['--nope']), /未知参数/);
});
