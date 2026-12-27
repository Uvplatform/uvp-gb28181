import assert from 'node:assert/strict';
import { existsSync, readFileSync } from 'node:fs';
import test from 'node:test';

const readme = readFileSync(new URL('../README.md', import.meta.url), 'utf8');
const opening = readme.split('## ')[0];
const facts = readme.split('## 产品信息\n')[1]?.split(/\n## /)[0] || '';

test('README 开头明确产品品类、标准版本和技术栈', () => {
  assert.match(opening, /<h1[^>]*>UVP-GB28181[^<]*开源国标\s*28181\s*视频接入平台<\/h1>/);
  for (const text of ['Go（Golang）', 'Vue 3', 'ZLMediaKit', 'GB/T 28181-2016', 'GB/T 28181-2022', 'MIT']) {
    assert.ok(opening.includes(text), `开头缺少 ${text}`);
  }
});

test('产品信息提供部署条件与设备互通边界', () => {
  assert.ok(facts, '缺少可独立阅读的产品信息表');
  for (const text of ['Linux', 'Windows', 'Docker 单镜像', 'host', '信令', '媒体', '设备', '固件', '版本']) {
    assert.ok(facts.includes(text), `产品信息缺少 ${text}`);
  }
});

test('中英文快速上手与部署指南只提供同一套 Docker 单镜像命令', () => {
  const files = ['README.md', 'README_en.md', 'deploy/all-in-one/README.md'];
  let expected;
  for (const file of files) {
    const doc = readFileSync(new URL('../' + file, import.meta.url), 'utf8');
    assert.doesNotMatch(doc, /\bcompose\b|四镜像|多镜像|four-image|--port-base|uvp-gb28181-(backend|frontend|redis|zlm)\b/i, file);
    const shell = doc.replace(/\\\r?\n\s*/g, ' ');
    const pull = shell.match(/^docker pull (uvplatform\/uvp-gb28181:[\w.-]+)/m);
    const run = shell.match(/^docker run -d .+$/m)?.[0];
    assert.ok(pull && run, file + ' 缺少单镜像拉取或启动命令');
    assert.ok(run.endsWith(' ' + pull[1]), file + ' 拉取和启动的镜像必须相同');
    for (const flag of ['--name uvp-gb28181', '--network host', '--restart unless-stopped', '--stop-timeout 45', '-v /opt/uvp:/data']) {
      assert.ok(run.includes(flag), file + ' 缺少 ' + flag);
    }
    assert.doesNotMatch(run, /(?:^|\s)(?:-p\b|--publish\b|--privileged\b)|docker\.sock/, file);
    expected ??= run;
    assert.equal(run, expected, file + ' 的启动命令与中文版不同');
    assert.match(doc, /docker inspect .*\{\{\.State\.Health\.Status\}\}.*uvp-gb28181/, file);
    assert.match(doc, /http:\/\/[^\s/]+:51000/, file);
  }
});

test('产品信息引用可核验的仓库文件', () => {
  const targets = [...facts.matchAll(/\[[^\]]+\]\(([^)]+)\)/g)].map((match) => match[1]);
  assert.ok(targets.includes('LICENSE'), '许可证应链接到真实许可文件');
  assert.ok(targets.includes('deploy/standalone/README.md'), '应提供 Linux 部署依据');
  assert.ok(targets.includes('deploy/standalone-windows/README.md'), '应提供 Windows 部署依据');
  for (const target of targets.filter((target) => !/^https?:/.test(target))) {
    assert.ok(existsSync(new URL(`../${target.split('#')[0]}`, import.meta.url)), `失效链接 ${target}`);
  }
});

test('README 直接展示联系与支持二维码', () => {
  const contact = readme.split('## 联系我\n')[1]?.split(/\n## /)[0] || '';
  assert.ok(contact, '缺少联系我章节');
  assert.doesNotMatch(contact, /\]\(SUPPORT\.md\)|<details\b/, '联系信息应直接展示');
  for (const target of ['docs/contact/wechat-card.jpg', 'docs/contact/wechat-pay.jpg', 'docs/contact/alipay-pay.jpg']) {
    assert.ok(contact.includes('src="' + target + '"'), '缺少直接展示的图片 ' + target);
    assert.ok(existsSync(new URL('../' + target, import.meta.url)), '联系图片不存在 ' + target);
  }
});
