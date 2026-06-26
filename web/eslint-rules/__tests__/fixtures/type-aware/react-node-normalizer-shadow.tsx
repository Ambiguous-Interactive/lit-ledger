import { normalizeRenderableSlot } from "@/lib/renderable-slot";

export function Banner({ title }: { title?: React.ReactNode }) {
  function normalizeRenderableSlot(value: React.ReactNode) {
    return value;
  }

  const renderedTitle = normalizeRenderableSlot(title);
  return renderedTitle !== null ? <div>{renderedTitle}</div> : null;
}
