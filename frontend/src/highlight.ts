import { inject, type InjectionKey } from "vue";
export type Highlight = (
  id: string,
) => "selected" | "linked" | "muted" | undefined;
export const highlightKey: InjectionKey<Highlight> =
  Symbol("topology highlight");
export const useHighlight = () => inject(highlightKey, () => undefined);
