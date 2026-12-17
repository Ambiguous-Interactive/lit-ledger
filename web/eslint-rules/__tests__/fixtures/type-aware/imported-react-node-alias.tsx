import type { ReactNode } from "react";

type RichText = ReactNode;

interface ToastProps {
  description?: RichText;
}

export function Toast({ description }: ToastProps) {
  return <p>{description}</p>;
}
