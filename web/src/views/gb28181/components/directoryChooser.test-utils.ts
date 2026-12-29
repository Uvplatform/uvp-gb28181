import { defineComponent, provide, inject, h } from "vue";

// Render the real chooser's two slots inline in component tests. Arco normally
// teleports its options, which leaves them outside the mounted wrapper.
export const directoryDropdownStubs = {
  "a-dropdown": defineComponent({
    emits: ["select", "update:popupVisible"],
    setup(_, { slots, emit }) {
      provide("selectView", (view: string) => emit("select", view));
      return () => h("div", [slots.default?.(), slots.content?.()]);
    }
  }),
  "a-dgroup": { template: "<section><slot/></section>" },
  "a-doption": defineComponent({
    props: { value: String },
    setup(props, { slots }) {
      const select = inject<(view?: string) => void>("selectView");
      return () => h("button", { onClick: () => select?.(props.value) }, slots.default?.());
    }
  })
};
