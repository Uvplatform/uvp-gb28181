<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { Building2, FolderTree, MapPin, Search } from "@lucide/vue";
import { type Folder, ancestry } from "../resources/directory";
import PublicationModes from "./PublicationModes.vue";
import { changeStructure, mappingError, streetModes, structureOf, type Publication, type StreetMode } from "./publication";

const props = defineProps<{
  value: Publication;
  platform: string;
  folders: Folder[];
  hasPrivate: boolean;
  readOnly: boolean;
  busy: boolean;
  unavailable: boolean;
}>();
const emit = defineEmits<{ close: []; apply: [value: Publication, editPrivate: boolean] }>();
const mappings = ref<Record<string, string>>({ ...props.value.directoryOptions.streetMappings });
const draft = ref<Publication>({
  ...props.value,
  directoryOptions: { ...props.value.directoryOptions, streetMappings: mappings.value }
});
const options = computed(() => draft.value.directoryOptions);
const mode = computed(() => streetModes.find(m => m.key === options.value.streetMode)!);
const query = ref("");
const page = ref(1);
const size = 6;
const streets = computed(() => {
  const names = new Map<string, string>();
  for (const n of props.folders) {
    if (n.kind === "civil" && /^\d{9}$/.test(n.code) && !n.readOnly) names.set(n.code, n.name);
  }
  for (const code of Object.keys(mappings.value)) if (!names.has(code)) names.set(code, "已保存的街道");
  return [...names].map(([code, name]) => ({ code, name })).sort((a, b) => a.code.localeCompare(b.code));
});
const units = computed(
  () => new Set(props.folders.filter(n => n.kind === "civil" && !n.readOnly && n.code.length === 8).map(n => n.code))
);
const filtered = computed(() =>
  streets.value.filter(n => [n.name, n.code, mappings.value[n.code] || ""].some(v => v.includes(query.value.trim())))
);
const visible = computed(() => filtered.value.slice((page.value - 1) * size, page.value * size));
const mappingActive = computed(() => draft.value.publishCivil && mode.value.key === "mapping");
const invalid = computed(() => (mappingActive.value ? mappingError(mappings.value, units.value) : ""));
const privateFirst = computed(() => draft.value.publishGroup && options.value.groupSource === "privateFirst");
const sample = computed(() => {
  const street =
    props.folders.find(
      n => n.kind === "civil" && !n.readOnly && n.code.length === 9 && (mode.value.key !== "mapping" || mappings.value[n.code])
    ) || props.folders.find(n => n.kind === "civil" && !n.readOnly && n.code.length === 9);
  if (!street) return "";
  const chain = ancestry(props.folders, street.id);
  const parent = chain.slice(0, -1).map(n => n.name);
  const result = parent.join(" / ");
  if (mode.value.key === "business") return result + "　·　分组 " + [parent.at(-1), street.name].join(" / ");
  const code = mode.value.key === "uvp" ? street.code : mode.value.key === "mapping" ? mappings.value[street.code] : "";
  return code ? result + " / " + street.name + "（" + code + "）" : street.name + " → " + result;
});
watch(query, () => (page.value = 1));
watch(filtered, entries => (page.value = Math.min(page.value, Math.max(1, Math.ceil(entries.length / size)))));
function choose(mode: StreetMode) {
  if (mode === "business") draft.value = changeStructure(draft.value, "both");
  draft.value.directoryOptions.streetMode = mode;
}
function setMapping(street: string, value: string) {
  const code = value.trim();
  if (code) mappings.value[street] = code;
  else delete mappings.value[street];
}
function apply() {
  if (props.readOnly || invalid.value) return;
  // Inactive rules keep the last applied table. An unfinished edit must not
  // stop the operator from switching back to standard publication.
  const streetMappings = mappingActive.value ? mappings.value : props.value.directoryOptions.streetMappings;
  emit(
    "apply",
    { ...draft.value, directoryOptions: { ...options.value, streetMappings: { ...streetMappings } } },
    privateFirst.value && !props.hasPrivate
  );
}
</script>
<template>
  <a-modal
    visible
    title="发布设置"
    modal-class="uvp-system-dialog"
    width="min(710px, calc(100vw - 32px))"
    :mask-closable="false"
    @cancel="emit('close')"
  >
    <div class="publication-settings">
      <div class="platform">
        <Building2 :size="16" /><strong>{{ platform }}</strong
        ><span>{{ readOnly ? "仅查看" : "仅影响此上级，保存共享后生效" }}</span>
      </div>
      <section>
        <h3>发布结构</h3>
        <PublicationModes :value="structureOf(draft)" :disabled="readOnly" @change="draft = changeStructure(draft, $event)" />
        <p v-if="draft.publishCivil && draft.publishGroup">同一通道同时携带区划与分组信息，只发布一次。</p>
      </section>
      <section v-if="draft.publishCivil">
        <h3><MapPin :size="15" />街道层级处理</h3>
        <div class="modes" role="group" aria-label="街道层级处理">
          <button
            v-for="m in streetModes"
            :key="m.key"
            type="button"
            :aria-pressed="mode.key === m.key"
            :disabled="readOnly"
            :data-street="m.key"
            @click="choose(m.key)"
          >
            {{ m.label }}
          </button>
        </div>
        <p :class="{ warn: mode.key === 'uvp' }">{{ mode.hint }}</p>
        <div v-if="mode.key === 'mapping'" class="mapping">
          <div class="mapping-bar">
            <a-input v-model="query" allow-clear size="small" placeholder="搜索街道名称或编码" aria-label="查找街道">
              <template #prefix><Search :size="14" /></template>
            </a-input>
            <span>已映射 {{ Object.keys(mappings).length }} / {{ streets.length }}</span>
          </div>
          <a-spin v-if="busy" />
          <p v-else-if="unavailable">暂时无法读取本地目录，已保存的映射会保留。</p>
          <div v-for="street in visible" :key="street.code" class="mapping-row">
            <strong>{{ street.name }}</strong>
            <code>{{ street.code }}</code>
            <a-input
              :model-value="mappings[street.code] || ''"
              :max-length="20"
              :disabled="readOnly"
              allow-clear
              size="small"
              :input-attrs="{ 'aria-label': street.name + '基层接入单位编码', inputmode: 'numeric' }"
              placeholder="8 位编码"
              @update:model-value="setMapping(street.code, $event)"
            />
          </div>
          <p v-if="!busy && !unavailable && !visible.length">{{ query ? "没有匹配的街道" : "本地行政区划中暂无 9 位街道。" }}</p>
          <a-pagination
            v-if="filtered.length > size"
            v-model:current="page"
            size="small"
            :total="filtered.length"
            :page-size="size"
            simple
          />
        </div>
        <div v-if="sample" class="example"><span>路径示例</span>{{ sample }}</div>
      </section>
      <section v-if="draft.publishGroup">
        <h3><FolderTree :size="15" />业务分组来源</h3>
        <div class="sources" role="group" aria-label="业务分组来源">
          <button
            v-for="source in ['resource', 'privateFirst'] as const"
            :key="source"
            type="button"
            :aria-pressed="options.groupSource === source"
            :disabled="readOnly"
            :data-source="source"
            @click="options.groupSource = source"
          >
            <strong>{{ source === "resource" ? "复用资源目录" : "优先使用平台专属目录" }}</strong>
            <span>{{
              source === "resource" ? "沿用本地分组和虚拟组织，无需重复建树。" : "专属绑定优先，其余通道沿用本地目录。"
            }}</span>
          </button>
        </div>
        <p v-if="hasPrivate && !privateFirst">已保留专属目录及绑定，切回后可继续使用。</p>
        <p v-if="mode.key === 'business' && privateFirst">已有专属绑定的通道会保留原分组。</p>
      </section>
      <a-alert v-if="invalid" type="error">{{ invalid }}</a-alert>
    </div>
    <template #footer>
      <a-button @click="emit('close')">{{ readOnly ? "关闭" : "取消" }}</a-button>
      <a-button v-if="!readOnly" type="primary" :disabled="!!invalid" data-action="apply-settings" @click="apply">
        {{ privateFirst && !hasPrivate ? "应用并建立专属目录" : "应用到草稿" }}
      </a-button>
    </template>
  </a-modal>
</template>
<style scoped>
.publication-settings {
  display: grid;
  gap: 20px;
  max-height: min(70vh, calc(100dvh - 230px));
  overflow: auto;
  font-size: 13px;
  color: var(--uvp-text-primary);
}
.platform,
h3,
.mapping-bar,
.example {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
}
.platform strong {
  overflow-wrap: anywhere;
}
.platform span {
  margin-left: auto;
}
h3 {
  margin: 0 0 10px;
  font-size: 14px;
}
.platform svg,
h3 svg {
  color: var(--uvp-brand);
}
p,
.platform span,
.sources span,
.mapping-bar,
code {
  font-size: 12px;
  line-height: 1.65;
  color: var(--uvp-text-secondary);
}
p {
  margin: 7px 0 0;
}
p.warn {
  color: rgb(var(--orange-6));
}
.modes,
.sources {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 7px;
}
.sources {
  grid-template-columns: 1fr 1fr;
}
button {
  padding: 9px 5px;
  font: inherit;
  color: var(--uvp-text-secondary);
  cursor: pointer;
  background: var(--uvp-panel-bg);
  border: 1px solid var(--uvp-panel-border);
  border-radius: 7px;
}
button:disabled {
  cursor: default;
}
button:enabled:hover,
button[aria-pressed="true"] {
  font-weight: 600;
  color: var(--uvp-brand-strong);
  background: var(--uvp-brand-soft);
  border-color: var(--uvp-brand);
}
.sources button {
  display: grid;
  gap: 5px;
  padding: 11px;
  text-align: left;
}
.sources span {
  font-weight: 400;
}
.mapping {
  padding: 10px 12px;
  margin-top: 10px;
  border: 1px solid var(--uvp-panel-border);
  border-radius: 8px;
}
.mapping-bar {
  justify-content: space-between;
  margin-bottom: 5px;
}
.mapping-bar :deep(.arco-input-wrapper) {
  width: 210px;
}
.mapping-row {
  display: grid;
  grid-template-columns: 1fr 100px minmax(120px, 33%);
  gap: 8px;
  align-items: center;
  padding: 6px 0;
  border-top: 1px solid var(--uvp-panel-border);
}
.mapping-row strong {
  overflow: hidden;
  text-overflow: ellipsis;
  font-weight: 500;
  white-space: nowrap;
}
.example {
  padding: 8px 10px;
  margin-top: 9px;
  font-size: 12px;
  line-height: 1.6;
  background: var(--uvp-dialog-control-bg);
  border-radius: 6px;
}
.example span {
  color: var(--uvp-brand-strong);
}

@media (width <= 630px) {
  .modes {
    grid-template-columns: 1fr 1fr;
  }
  .sources {
    grid-template-columns: 1fr;
  }
  .mapping-row {
    grid-template-columns: 1fr 120px;
  }
  .mapping-row strong {
    grid-column: 1/-1;
  }
}
</style>
