<script setup lang="ts">
import { computed, nextTick, ref, shallowRef, watch } from "vue";
import { Check, CircleCheck, Search, MapPin, Layers, Building2, Zap, ChevronRight } from "@lucide/vue";
import { pinyin } from "pinyin-pro";
import { Message } from "@arco-design/web-vue";
import { names, children, chain, plan, levels, parent, validateImport, codes } from "./civil";
import { saveTree, type Folder, type Row } from "./directory";
const props = defineProps<{ nodes: Folder[]; start: string; lock?: boolean; mode: "quick" | "pick" | "import" }>();
const emit = defineEmits<{ close: []; saved: [code: string] }>();
const existing = computed(() => new Map(props.nodes.map(n => [n.code, n])));
const quick = ref(props.mode === "quick"),
  path = ref(props.start),
  root = ref(props.start && (props.lock || names[props.start]) ? props.start : "");
const search = ref(""),
  busy = ref(false),
  error = ref(""),
  selected = ref(new Set<string>()),
  review = ref(false),
  imported = shallowRef<Row[]>([]);
const lowerBound = props.lock ? props.start : "";
const options = (code: string) => children.get(code) || [];
const scope = computed(() => [
  root.value.slice(0, 2),
  root.value.length >= 4 ? root.value.slice(0, 4) : "",
  root.value.length === 6 ? root.value : ""
]);
const available = computed(() =>
  !root.value ? [] : [4, 6, 9].filter(l => l > root.value.length && codes.some(c => c.length === l && c.startsWith(root.value)))
);
const depth = ref(6);
watch(
  available,
  ls => {
    depth.value = ls.includes(6) ? 6 : ls[0];
  },
  { immediate: true }
);
const rows = computed(() =>
  props.mode === "import"
    ? imported.value
    : quick.value
      ? available.value.length
        ? plan([root.value], depth.value)
        : []
      : plan([...selected.value])
);
const additions = computed(() => rows.value.filter(r => !existing.value.has(r.code)));
const summary = computed(() =>
  [2, 4, 6, 8, 9]
    .map(level => ({
      level,
      total: rows.value.filter(r => r.code.length === level).length,
      fresh: additions.value.filter(r => r.code.length === level).length
    }))
    .filter(r => r.total)
);
const label = (c: string) => existing.value.get(c)?.name || names[c] || c;
const full = (c: string) => chain(c).map(label).join(" / ");
const searchIndex = new Map<string, string>();
function matches(c: string, q: string) {
  if (c.includes(q) || names[c].includes(q)) return true;
  if (!/^[a-z]+$/.test(q)) return false;
  if (!searchIndex.has(names[c])) {
    const chars = pinyin(names[c], { toneType: "none", type: "array" });
    searchIndex.set(names[c], (chars.join("") + " " + chars.map(w => w[0]).join("")).toLowerCase());
  }
  return searchIndex.get(names[c])!.includes(q);
}
const query = ref("");
let timer: ReturnType<typeof setTimeout>;
watch(search, (text, _, cleanup) => {
  timer = setTimeout(() => (query.value = text.trim().toLowerCase()), 200);
  cleanup(() => clearTimeout(timer));
});
const hits = computed(() => {
  if (!query.value) return [];
  const out: string[] = [];
  for (const c of codes)
    if (c.startsWith(lowerBound) && c !== lowerBound && matches(c, query.value)) {
      out.push(c);
      if (out.length === 100) break;
    }
  return out;
});
const columns = computed(() => {
  const [p, m, d] = chain(path.value);
  return [
    ["省级", ""],
    ["市级", p],
    ["区县", m],
    ["乡镇街道", d || m]
  ].map(([title, up], i) => ({ title, list: up === undefined ? [] : options(up).filter(c => c.length === [2, 4, 6, 9][i]) }));
});
const columnList = ref<HTMLElement>();
const focusCode = ref("");
// Searching by code or pinyin can jump to a province well below the fold.
// Scroll the affected columns only, preserving the modal and page position.
watch([columnList, path, focusCode], async () => {
  await nextTick();
  const list = columnList.value;
  if (!list) return;
  for (const column of Array.from(list.querySelectorAll("section"))) {
    const active = column.querySelector<HTMLElement>("button.active");
    if (!active) continue;
    const row = active.getBoundingClientRect();
    const bounds = column.getBoundingClientRect();
    if (row.top < bounds.top + 40 || row.bottom > bounds.bottom) {
      column.scrollTop += row.top - bounds.top - column.clientHeight / 2 + row.height / 2;
    }
  }
});
function choose(c: string) {
  if (!c.startsWith(lowerBound)) return;
  focusCode.value = c;
  search.value = "";
  query.value = "";
  review.value = false;
  if (c.length < 6) {
    path.value = c;
    selected.value.clear();
    if (!existing.value.has(c)) selected.value.add(c);
    return;
  }
  for (const prior of selected.value) if (prior.length < 6) selected.value.delete(prior);
  path.value = c.length === 9 ? parent(c) : c;
  if (existing.value.has(c)) return;
  if (selected.value.has(c)) selected.value.delete(c);
  else selected.value.add(c);
}
function startQuick() {
  root.value = path.value;
  quick.value = true;
}
async function importSheet(ev: Event) {
  const input = ev.target as HTMLInputElement,
    file = input.files?.[0];
  if (!file) return;
  imported.value = [];
  error.value = "";
  try {
    if (file.size > 5 * 1024 * 1024) throw Error("文件请控制在 5 MB 以内");
    const x = await import("xlsx");
    const book = x.read(await file.arrayBuffer(), { sheetRows: 10002, sheets: 0 });
    const data = x.utils.sheet_to_json<Record<string, string>>(book.Sheets[book.SheetNames[0]], { raw: false });
    if (!data.length || data.length > 10000) throw Error("请导入 1 至 10000 个区划");
    imported.value = validateImport(
      data.map(r => ({ name: String(r["区划名称"] || "").trim(), code: String(r["区划编码"] || "").trim() })),
      props.nodes
    );
  } catch (e) {
    error.value = e instanceof Error ? e.message : "读取失败";
  } finally {
    input.value = "";
  }
}
async function submit() {
  if (!additions.value.length || busy.value) return;
  error.value = "";
  busy.value = true;
  try {
    const result = await saveTree({
      action: "build",
      kind: "civil",
      rows: rows.value.map(row => ({ code: row.code, name: existing.value.get(row.code)?.name || row.name }))
    });
    Message.success("已创建 " + result.added + " 个区划，跳过 " + result.skipped + " 个");
    emit("saved", quick.value ? root.value : [...selected.value][0] || rows.value[0].code);
  } catch (e) {
    error.value = e instanceof Error ? e.message : "创建失败，请重试";
  } finally {
    busy.value = false;
  }
}
</script>
<template>
  <a-modal
    modal-class="uvp-system-dialog resource-civil-dialog"
    visible
    :width="quick || mode === 'import' ? 'min(746px, 94vw)' : 'min(960px, 94vw)'"
    :mask-closable="false"
    :closable="!busy"
    :esc-to-close="!busy"
    @cancel="emit('close')"
  >
    <template #title>{{
      mode === "import" ? "导入行政区划" : quick ? (lock ? "快速补齐下级" : "快速建树") : "从区划库选择"
    }}</template>
    <div class="picker">
      <template v-if="quick">
        <strong>起始区域</strong>
        <div class="scope">
          <label v-for="(v, i) in scope" :key="i"
            >{{ ["省级", "市级", "区县级"][i] }}
            <a-select
              :model-value="i === 0 && !v ? undefined : v"
              placeholder="请选择省份"
              :disabled="
                lowerBound.length >= 2 * (i + 1) ||
                (i > 0 && !scope[i - 1]) ||
                (i === 2 && !options(scope[1]).some(c => c.length === 6))
              "
              @change="(value: unknown) => (root = String(value || scope[i - 1]))"
            >
              <a-option v-if="i" value="">{{
                i === 1 ? "全部城市" : scope[1] && options(scope[1])[0]?.length === 9 ? "市直管乡镇街道" : "全部区县"
              }}</a-option>
              <a-option
                v-for="c in options(i === 0 ? '' : scope[i - 1] || '-').filter(c => c.length === (i + 1) * 2)"
                :key="c"
                :value="c"
                >{{ label(c) }}</a-option
              >
            </a-select>
          </label>
        </div>
        <strong>创建深度</strong>
        <a-alert v-if="!root">请选择起始省份，再设置创建深度。</a-alert>
        <a-alert v-else-if="!available.length" type="warning">区划库没有收录当前节点的下级，请使用手工新建。</a-alert>
        <div class="depth">
          <button v-for="d in available" :key="d" :aria-pressed="depth === d" @click="depth = d">
            <component :is="d === 4 ? Building2 : d === 6 ? Layers : MapPin" :size="19" /><span
              >创建至{{ levels[d]
              }}<small>{{
                available.indexOf(d) === 0
                  ? "仅直属下级"
                  : available
                      .filter(n => n <= d)
                      .map(n => levels[n])
                      .join(" / ")
              }}</small></span
            ><CircleCheck v-if="depth === d" :size="16" />
          </button>
        </div>
      </template>
      <template v-if="mode === 'import'"
        ><p>Excel 第一张表需包含「区划编码」「区划名称」两列。新建下级时请一并提供缺失的上级。</p>
        <input type="file" accept=".xlsx,.xls" @change="importSheet"
      /></template>
      <template v-if="quick || mode === 'import'">
        <strong
          >创建预览 <small>{{ quick ? full(root) : "" }}</small></strong
        >
        <table>
          <thead>
            <tr>
              <th>区划层级</th>
              <th>区划总数</th>
              <th>已存在</th>
              <th>待创建</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="r in summary" :key="r.level">
              <td>{{ levels[r.level] }}</td>
              <td>{{ r.total.toLocaleString() }}</td>
              <td>{{ r.total - r.fresh }}</td>
              <td>{{ r.fresh.toLocaleString() }}</td>
            </tr>
          </tbody>
        </table>
        <small>跳过已有编码，保留本地名称、设备归属和级联授权。</small>
      </template>
      <template v-else>
        <a-input
          v-model="search"
          allow-clear
          placeholder="搜索区划名称、编码、拼音或首字母"
          @press-enter="hits[0] && choose(hits[0])"
          ><template #prefix><Search :size="15" /></template
        ></a-input>
        <div class="toolbar">
          <span>{{ full(path) || "请选择省份" }}</span>
          <button
            v-if="path && options(path).length && (!selected.size || (selected.size === 1 && selected.has(path)))"
            @click="startQuick"
          >
            <Zap :size="14" />{{ path.length === 2 ? "创建全省区划" : path.length === 4 ? "创建全市区划" : "创建下级区划" }}
          </button>
        </div>
        <div v-if="query" class="results">
          <button v-for="c in hits" :key="c" @click="choose(c)">
            {{ full(c) }} <small>{{ c }}</small
            ><Check v-if="selected.has(c)" :size="15" />
          </button>
          <p v-if="!hits.length">暂无匹配的区划</p>
          <small v-if="hits.length === 100">仅显示前 100 项，请缩小搜索范围。</small>
        </div>
        <div v-else-if="review" class="results">
          <button v-for="c in selected" :key="c" @click="selected.delete(c)">{{ full(c) }} <small>移除</small></button>
        </div>
        <div v-else ref="columnList" class="columns">
          <section v-for="col in columns" :key="col.title">
            <strong>{{ col.title }}</strong>
            <button
              v-for="c in col.list"
              :key="c"
              :disabled="!!lowerBound && !c.startsWith(lowerBound)"
              :class="{ active: path.startsWith(c) || focusCode === c }"
              :aria-pressed="selected.has(c)"
              @click="choose(c)"
            >
              <span>{{ label(c) }}</span
              ><Check v-if="selected.has(c)" :size="15" /><small v-else-if="existing.has(c)">已有</small
              ><ChevronRight v-else-if="options(c).length" :size="13" />
            </button>
          </section>
        </div>
        <div class="toolbar">
          <span>省、市单选，区县和乡镇街道可多选。缺少的上级将自动补齐。</span
          ><button @click="review = !review">{{ review ? "返回选择" : "已选 " + selected.size + " 项" }}</button
          ><button
            @click="
              selected.clear();
              review = false;
            "
          >
            清空
          </button>
        </div>
      </template>
      <a-alert v-if="error" type="error">{{ error }}</a-alert>
    </div>
    <template #footer
      ><div class="actions">
        <span
          >{{
            !additions.length && rows.length ? "所选区划已全部创建" : "将新增 " + additions.length.toLocaleString() + " 个区划"
          }}
          <small v-if="rows.length">跳过 {{ rows.length - additions.length }} 个</small></span
        >
        <a-button :disabled="busy" @click="quick && mode === 'pick' ? (quick = false) : emit('close')">{{
          quick && mode === "pick" ? "返回选择" : "取消"
        }}</a-button>
        <a-button type="primary" :disabled="!additions.length" :loading="busy" @click="submit">{{
          busy ? "正在创建" : error ? "重试" : "确认创建"
        }}</a-button>
      </div></template
    >
  </a-modal>
</template>
<style scoped>
.picker {
  display: grid;
  gap: 15px;
  max-height: 68vh;
  overflow: auto;
  font-size: 14px;
  color: var(--uvp-text-primary);
}
.scope,
.depth,
.actions,
.toolbar,
.picker button,
strong {
  display: flex;
  gap: 10px;
  align-items: center;
}
.scope label,
.depth button,
.toolbar span,
.actions span {
  flex: 1;
  min-width: 0;
}
.scope label,
small,
.toolbar {
  font-size: 12px;
  font-weight: 400;
  color: var(--uvp-text-secondary);
}
.scope label {
  display: grid;
  gap: 6px;
}
strong,
.picker button {
  justify-content: space-between;
}
.picker button {
  padding: 0;
  font: inherit;
  color: var(--uvp-brand);
  cursor: pointer;
  background: none;
  border: none;
}
.depth button {
  justify-content: start;
  padding: 13px 12px;
  font-weight: 600;
  color: inherit;
  text-align: left;
  border: 1px solid var(--uvp-panel-border);
  border-radius: 7px;
}
.depth span {
  flex: 1;
}
.depth small {
  display: block;
  margin-top: 5px;
}
.depth button[aria-pressed="true"],
.picker button:hover:not(:disabled),
.columns button[aria-pressed="true"] {
  color: var(--uvp-brand);
  background: var(--uvp-sidebar-active-bg);
  border-color: var(--uvp-brand);
}
table,
.columns,
.results {
  overflow: hidden;
  font-size: 13px;
  border-spacing: 0;
  border: 1px solid var(--uvp-panel-border);
  border-radius: 6px;
}
th,
td {
  padding: 10px 16px;
  text-align: right;
}
th:first-child,
td:first-child {
  text-align: left;
}
th,
.columns strong,
.columns button.active {
  background: var(--uvp-list-toolbar-bg);
}
.columns button.active {
  font-weight: 600;
  color: var(--uvp-brand);
}
td {
  border-top: 1px solid var(--uvp-panel-border);
}
td:last-child {
  font-weight: 600;
  color: var(--uvp-brand);
}
.columns,
.results {
  height: clamp(200px, 41vh, 370px);
}
.columns {
  display: grid;
  grid-template-columns: repeat(4, minmax(160px, 1fr));
  overflow-x: auto;
}
.columns section,
.results {
  overflow-y: auto;
}
.columns section + section {
  border-left: 1px solid var(--uvp-panel-border);
}
.columns strong {
  position: sticky;
  top: 0;
  padding: 10px 13px;
}
.columns button,
.results button {
  width: 100%;
  min-height: 36px;
  padding: 9px 13px;
  color: inherit;
  text-align: left;
}
.picker button:disabled {
  cursor: default;
  opacity: 0.45;
}
.actions {
  text-align: left;
}

@media (width <= 700px) {
  .depth,
  .toolbar,
  .actions {
    flex-wrap: wrap;
  }
  .depth button {
    min-width: 170px;
  }
  .actions span {
    min-width: 145px;
  }
  td,
  th {
    padding: 8px;
  }
}
.scope :deep(.arco-select-view-single) {
  height: 36px;
  background: var(--uvp-panel-bg);
  border: 1px solid var(--uvp-panel-border);
  border-radius: 5px;
}
.scope :deep(.arco-select-view-disabled) {
  background: var(--uvp-list-toolbar-bg);
}
.actions :deep(.arco-btn) {
  justify-content: center;
}
</style>
