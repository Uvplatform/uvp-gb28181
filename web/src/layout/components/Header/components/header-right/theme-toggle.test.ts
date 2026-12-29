import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { createPinia, setActivePinia } from "pinia";
import { beforeEach, describe, expect, it } from "vitest";
import { ref, watch } from "vue";
import { useThemeMethods } from "@/hooks/useThemeMethods";
import { useThemeConfig } from "@/store/modules/theme-config";

const readSource = (path: string) => readFileSync(resolve(process.cwd(), path), "utf8");

describe("header theme toggle", () => {
  beforeEach(() => {
    Object.assign(globalThis, { ref, watch });
    setActivePinia(createPinia());
    document.body.removeAttribute("arco-theme");
    document.body.removeAttribute("uvp-dark-style");
  });

  it("switches directly between light and night blue-gray without a style dropdown", () => {
    const headerActions = readSource("src/layout/components/Header/components/header-right/index.vue");
    const settingsSource = readSource("src/layout/components/Header/components/theme-settings/index.vue");

    expect(headerActions).toContain('@click="toggleThemeMode"');
    expect(headerActions).not.toContain("onThemeModeSelect");
    expect(settingsSource).not.toContain("暗色风格");
  });

  it("removes the retired system notice entry from the header", () => {
    const headerSource = readSource("src/layout/components/Header/components/header-right/index.vue");

    expect(headerSource).not.toContain("system-notice");
    expect(headerSource).not.toContain("<Notice />");
    expect(headerSource).not.toContain("components/Header/components/Notice");
  });

  it("removes the retired frosted-black theme from runtime and styles", () => {
    const sources = [
      "src/store/modules/theme-config.ts",
      "src/hooks/useThemeMethods.ts",
      "src/layout/components/Header/components/header-right/index.vue",
      "src/layout/components/Header/components/theme-settings/index.vue",
      "src/views/gb28181/device-record-playback/index.vue",
      "src/style/var/uvp-ui-tokens.scss",
      "src/style/model/uvp-ui-language.scss"
    ].map(readSource);

    expect(sources.join("\n")).not.toContain("frostedBlack");
  });

  it("clears a stale dark-style attribute when enabling the night blue-gray theme", () => {
    const themeStore = useThemeConfig();
    document.body.setAttribute("uvp-dark-style", "frostedBlack");

    themeStore.darkMode = true;
    useThemeMethods().setDarkMode();

    expect(document.body.getAttribute("arco-theme")).toBe("dark");
    expect(document.body.hasAttribute("uvp-dark-style")).toBe(false);
  });

  it("uses adaptive theme tokens for select and dropdown surfaces", () => {
    const overridesSource = readSource("src/styles/arco-overrides.scss");

    expect(overridesSource).toMatch(/\.arco-select-view\s*\{[^}]*background:\s*var\(--uvp-dialog-control-bg\)/s);
    expect(overridesSource).toMatch(
      /\.arco-select-dropdown(?:,\s*\.arco-tree-select-popup)?\s*\{[^}]*background:\s*var\(--uvp-popconfirm-bg\)/s
    );
    expect(overridesSource).toMatch(/\.arco-select-option\s*\{[^}]*background:\s*var\(--uvp-popconfirm-bg\)/s);
    expect(overridesSource).toMatch(/\.arco-dropdown\s*\{[^}]*background:\s*var\(--uvp-popconfirm-bg\)/s);
  });

  it("keeps custom primary buttons visually active in dark mode", () => {
    const overridesSource = readSource("src/styles/arco-overrides.scss");

    const darkPrimary = overridesSource.match(
      /body\[arco-theme="dark"\]\s*\{\s*:is\(\.arco-btn-primary, button\.btn-primary\)[\s\S]*?\n\}/
    )?.[0];
    expect(darkPrimary).toContain("&:not(.arco-btn-disabled, [disabled])");
    expect(darkPrimary).toMatch(/&:hover:not\(\.arco-btn-loading\)\s*\{[^}]*var\(--uvp-solid-hover-bg\)/);
    expect(darkPrimary).toMatch(/&:active:not\(\.arco-btn-loading\)\s*\{[^}]*var\(--uvp-solid-active-bg\)/);
    expect(darkPrimary).toMatch(/&\[disabled\]\s*\{[^}]*var\(--uvp-text-disabled\)/);
  });

  it("keeps the dark sidebar brand area on the navigation surface", () => {
    const tokensSource = readSource("src/style/var/uvp-ui-tokens.scss");

    expect(tokensSource).toMatch(/body\[arco-theme="dark"\]\s*\{[^}]*--uvp-sidebar-bg:\s*var\(--uvp-navigation-bg\)/s);
  });

  it("uses the directory search palette in global dark mode without requiring a dark-only sidebar", () => {
    const styles = readSource("src/style/model/uvp-ui-language.scss");
    const search = styles.match(/body\[arco-theme="dark"\] \.aside :is\(\.menu-search, \.menu-matches\)\s*\{[^}]*\}/)?.[0];
    expect(search).toContain("--color-bg-2: var(--uvp-page-bg)");
    expect(search).toContain("--color-border-2: var(--uvp-panel-border)");
    expect(search).toContain("--color-text-1: var(--uvp-text-primary)");
    expect(search).toContain("--color-fill-1: var(--uvp-surface-muted)");
    expect(styles).toMatch(/\.menu-search \.field:focus-within\s*\{\s*border-color: var\(--uvp-brand\)/);
  });

  it("switches themes without injecting a page transition", () => {
    const headerSource = readSource("src/layout/components/Header/components/header-right/index.vue");
    const themeStyles = readSource("src/style/model/uvp-ui-language.scss");

    expect(headerSource).not.toContain("uvp-theme-transitioning");
    expect(headerSource).not.toContain("startViewTransition");
    expect(themeStyles).not.toContain("uvp-theme-diagonal-wipe");
  });
});
