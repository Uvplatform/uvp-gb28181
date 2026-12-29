import { computed, ref, shallowReactive, shallowRef } from "vue";

export interface SelectionDevice {
  id: number;
  deviceId: string;
  name: string;
}

export interface OperationResultIds {
  changed?: number[];
  skipped?: number[];
  failed?: number[];
}

export function useCrossPageSelection<T extends SelectionDevice = SelectionDevice>() {
  const selected = shallowReactive(new Map<number, T>());
  const visiblePage = shallowRef<T[]>([]);
  const unavailableIds = ref<number[]>([]);

  const selectedDevices = computed(() => [...selected.values()]);
  const selectedIds = computed(() => selectedDevices.value.map(item => item.id));
  const selectedCount = computed(() => selectedDevices.value.length);
  const currentPageKeys = computed(() => visiblePage.value.filter(item => selected.has(item.id)).map(item => item.id));
  const hiddenCount = computed(() => selectedCount.value - currentPageKeys.value.length);

  const add = (device: T) => {
    selected.set(device.id, device);
  };

  const remove = (deviceId: number) => {
    selected.delete(deviceId);
  };

  const clear = () => {
    selected.clear();
  };

  const setVisiblePage = (devices: T[]) => {
    visiblePage.value = devices;
    for (const device of devices) {
      if (selected.has(device.id)) selected.set(device.id, device);
    }
  };

  const applyPageSelection = (devices: T[], checkedIds: number[]) => {
    setVisiblePage(devices);
    const checked = new Set(checkedIds);
    for (const device of devices) {
      if (checked.has(device.id)) selected.set(device.id, device);
      else selected.delete(device.id);
    }
  };

  const applyOperationResult = (result: OperationResultIds) => {
    for (const id of [...(result.changed ?? []), ...(result.skipped ?? [])]) selected.delete(id);
  };

  const removeUnavailable = (ids: number[]) => {
    const current = new Set(unavailableIds.value);
    for (const id of ids) {
      selected.delete(id);
      current.add(id);
    }
    unavailableIds.value = [...current];
  };

  return {
    selectedDevices,
    selectedIds,
    selectedCount,
    currentPageKeys,
    hiddenCount,
    unavailableIds,
    add,
    remove,
    clear,
    setVisiblePage,
    applyPageSelection,
    applyOperationResult,
    removeUnavailable
  };
}
