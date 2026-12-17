import type * as React from "react";

interface ToastRecord {
  description?: React.ReactNode;
}

export function ToastItem({ toast }: { toast: ToastRecord }) {
  return (
    <>
      {toast.description !== null && toast.description !== undefined ? (
        <div>{toast.description}</div>
      ) : null}
    </>
  );
}
