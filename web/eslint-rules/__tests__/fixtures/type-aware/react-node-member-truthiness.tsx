import type * as React from "react";

interface ToastRecord {
  description?: React.ReactNode;
}

export function ToastItem({ toast }: { toast: ToastRecord }) {
  return <div>{toast.description && <span>{toast.description}</span>}</div>;
}
