import assert from 'node:assert/strict';
import test from 'node:test';
import { chmodSync, copyFileSync, existsSync, mkdirSync, mkdtempSync, readFileSync, realpathSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { spawnSync } from 'node:child_process';

const path = relative => fileURLToPath(new URL('../' + relative, import.meta.url));
const source = relative => readFileSync(path(relative), 'utf8');
const linux = 'deploy/standalone/uvp-gb28181-ctl.sh';

test('upgrade runs the installed helper from the original working directory and returns its exit status', {
  skip: process.platform === 'win32'
}, () => {
  const tmp = mkdtempSync(join(realpathSync(tmpdir()), 'uvp-cli-'));
  try {
    const root = join(tmp, '安装 目录');
    const ctl = join(root, 'uvp-gb28181-ctl.sh');
    const updater = join(root, 'updater', 'uvp-updater');
    mkdirSync(join(root, 'updater'), { recursive: true });
    copyFileSync(path(linux), ctl);
    writeFileSync(updater, '#!/bin/bash\nprintf "%s\\n" "$PWD" "$@"\nexit 23\n');
    chmodSync(updater, 0o755);
    for (const args of [['./签名 包.upgrade.tar'], ['prepare', './签名 包.upgrade.tar'], ['status'], ['apply', 'a'.repeat(32)], ['cancel', 'b'.repeat(32)], ['rollback', 'c'.repeat(32)]]) {
      const result = spawnSync('/bin/bash', [ctl, 'upgrade', ...args], { cwd: tmp, encoding: 'utf8' });
      assert.equal(result.status, 23, result.stderr);
      const [cwd, action, socket, socketPath, registration, registrationPath, ...forwarded] = result.stdout.trim().split('\n');
      assert.equal(cwd, tmp);
      assert.deepEqual([action, socket, socketPath, registration, registrationPath],
        ['upgrade', '--socket', join(root, 'run/updater.sock'), '--registration', join(root, 'config/updater-registration.json')]);
      assert.deepEqual(forwarded, args);
    }
    for (const dir of ['logs', 'config', 'run', 'data', 'current']) assert.equal(existsSync(join(root, dir)), false, dir);
    rmSync(updater);
    const missing = spawnSync('/bin/bash', [ctl, 'upgrade', 'status'], { cwd: tmp, encoding: 'utf8' });
    assert.equal(missing.status, 1);
    assert.match(missing.stderr, /未找到本机升级助手/);
  } finally {
    rmSync(tmp, { recursive: true, force: true });
  }
});

test('Windows forwards both command operands without joining the argument string', () => {
  const script = source('deploy/standalone-windows/uvp-gb28181-ctl.ps1');
  assert.match(script, /Set-Location -LiteralPath \$OriginalLocation\.Path/);
  assert.match(script, /\$upgradeArgs \+= \$ServerBinary/);
  assert.match(script, /\$upgradeArgs \+= \$UpgradeTarget/);
  assert.match(script, /& \$UpdaterExe @upgradeArgs\s+exit \$LASTEXITCODE/);
  assert.match(source('deploy/standalone-windows/uvp-gb28181-ctl.cmd'), /uvp-gb28181-ctl\.ps1" %\*/);
});

test('standalone packages explicitly ship the seed without copying runtime uploads and snapshots', () => {
  const shell = source('deploy/standalone/build-standalone.sh');
  const ps = source('deploy/standalone-windows/build-standalone.ps1');
  assert.doesNotMatch(shell, /cp[^\n]*\$SERVER_DIR\/resource\/public/);
  assert.doesNotMatch(ps, /Copy-Tree[^\n]*\$srvPublic|Join-Path \$ServerDir 'resource\\public'/i);
  assert.match(shell, /uploads\/seed\/admin\.png/);
  assert.match(ps, /uploads\\seed/);
});

test('both guides use signed archives for manual upgrades and distinguish the installed control version', () => {
  for (const platform of ['standalone', 'standalone-windows']) {
    const text = source('deploy/' + platform + '/README.md');
    assert.match(text, /\.upgrade\.tar/);
    assert.doesNotMatch(text, /解压新包覆盖原目录|备份只需拷/);
    for (const sub of ['help', 'prepare', 'status', 'apply', 'cancel', 'rollback']) {
      assert.ok(text.includes('upgrade ' + sub), sub);
    }
    assert.match(text, /1\.2\.14/);
    assert.match(text, /gb-channel-snapshot/);
    for (const prerequisite of ['UVP_UPGRADE_DB_PASSWORD', 'mysqldump', 'pg_dump']) {
      assert.ok(text.includes(prerequisite), prerequisite);
    }
  }
});

test('a large CRLF ZLM configuration cannot abort the restart at the ffmpeg check', {
  skip: process.platform === 'win32'
}, () => {
  const root = mkdtempSync(join(realpathSync(tmpdir()), 'uvp-zlm-check-'));
  try {
    const ini = join(root, 'config.ini');
    const executable = join(root, 'ffmpeg');
    writeFileSync(executable, '#!/bin/sh\nexit 0\n', { mode: 0o755 });
    writeFileSync(ini, '[ffmpeg]\r\nbin = ./ffmpeg\r\n' + '; trailing material\r\n'.repeat(65536));
    const script = source(linux);
    const template = script.match(/^zlm_template_ffmpeg_bin\(\) \{[\s\S]*?^\}/m)?.[0];
    const check = script.match(/^zlm_ffmpeg_check\(\) \{[\s\S]*?^\}/m)?.[0];
    assert.ok(template && check);
    const probe = spawnSync('/bin/bash', ['-c', [
      'set -Eeuo pipefail', template, check, 'log() { echo "$*"; }',
      'bin="$(zlm_template_ffmpeg_bin)"', 'test "$bin" = ./ffmpeg', 'zlm_ffmpeg_check'
    ].join('\n')], { env: { ...process.env, ZLM_DIR: root, ZLM_INI: ini, ZLM_INI_PKG: ini }, encoding: 'utf8' });
    assert.equal(probe.status, 0, probe.stderr);
    assert.ok(probe.stdout.includes(executable), probe.stdout);
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
});

test('a helper restart cannot promote a candidate while the maintenance gate is closed', {
  skip: process.platform === 'win32'
}, () => {
  const root = mkdtempSync(join(realpathSync(tmpdir()), 'uvp-helper-'));
  try {
    const fn = source(linux).match(/^install_helper_image\(\) \{[\s\S]*?^\}/m)?.[0];
    assert.ok(fn);
    const current = join(root, 'current');
    const installed = join(root, 'updater', 'uvp-updater');
    const gate = join(root, 'gate.json');
    mkdirSync(join(current, 'updater'), { recursive: true });
    mkdirSync(join(root, 'updater'));
    writeFileSync(installed, 'old');
    writeFileSync(join(current, 'updater', 'uvp-updater'), 'candidate');
    const run = () => {
      const attempt = spawnSync('/bin/bash', ['-ec', [
        fn, 'updater_running() { return 1; }', 'ok() { :; }', 'det() { :; }', 'install_helper_image'
      ].join('\n')], { env: { ...process.env, UPDATER_BIN: installed, ACTIVE_ROOT: current, UPDATER_GATE_PATH: gate }, encoding: 'utf8' });
      assert.equal(attempt.status, 0, attempt.stderr);
      return readFileSync(installed, 'utf8');
    };
    for (const mode of ['blocked', 'candidate', 'recovery']) {
      writeFileSync(gate, JSON.stringify({ mode }));
      assert.equal(run(), 'old');
    }
    writeFileSync(installed + '.new', 'candidate');
    assert.equal(run(), 'old');
    writeFileSync(gate, '{"mode":"normal"}');
    assert.equal(run(), 'candidate');
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
});
