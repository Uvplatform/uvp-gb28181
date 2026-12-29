import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";

const source = readFileSync(resolve(process.cwd(), "src/views/gb28181/device-mgmt/components/DirectoryPanel.vue"), "utf8");

const treeStyles = readFileSync(resolve(process.cwd(), "src/views/gb28181/components/directory-tree.css"), "utf8");
const resources = readFileSync(resolve(process.cwd(), "src/views/gb28181/resources/ResourceTree.vue"), "utf8");

describe("device directory panel layout", () => {
  it("uses the shared compact picker, with its current view available to keyboard and screen reader users", () => {
    const picker = readFileSync(resolve(process.cwd(), "src/views/gb28181/components/DirectoryChooser.vue"), "utf8");
    expect(source).toContain("<DirectoryChooser");
    expect(source).toContain(':view="modelValue.view"');
    expect(source).not.toContain('class="directory-switch"');
    expect(picker).toContain('aria-haspopup="menu"');
    expect(picker).toContain(':aria-expanded="opened"');
    expect(picker).toContain(':aria-current="view === option"');
    expect(picker).toMatch(/white-space:\s*nowrap/);
    expect(picker).toContain("var(--uvp-brand)");
  });

  it("shares the directory styles and matches the resource virtual scroll row height", () => {
    for (const panel of [source, resources]) {
      expect(panel).toContain('components/directory-tree.css"');
      expect(panel).toContain('class="directory-row"');
      expect(panel).toContain('class="directory-node"');
    }
    const rowHeight = treeStyles.match(/\.directory-row\s*\{[^}]*?height:\s*(\d+)px/)?.[1];
    expect(rowHeight).toBeTruthy();
    expect(resources).toContain(`const rowHeight = ${rowHeight};`);
  });

  it("keeps tree padding inside its scroll viewport", () => {
    const treeRule = treeStyles.match(/\.directory-tree\s*\{([^}]*)\}/)?.[1] || "";

    expect(treeRule).toContain("box-sizing: border-box;");
    expect(treeRule).toContain("height: 100%;");
  });

  it("uses the theme-aware accessible success color for online counts", () => {
    expect(source).toMatch(/\.node-online-count\s*\{[^}]*color:\s*#158052;/s);
    expect(source).toMatch(
      /:global\(body\[arco-theme="dark"\]\s+\.directory-panel\s+\.node-online-count\)\s*\{[^}]*color:\s*#86efac;[^}]*\}/s
    );
  });

  it("uses the dark workspace surface for the directory loading mask", () => {
    expect(treeStyles).toContain(':global(body[arco-theme="dark"] .directory-tree-wrap.arco-spin .arco-spin-mask)');
    expect(treeStyles).toContain("background-color: rgb(16 25 35 / 78%) !important;");
  });
});
