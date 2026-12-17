import type * as React from "react";

interface BannerProps {
  title: React.ReactNode;
}

export function Banner({ title }: BannerProps) {
  return <p>{title}</p>;
}
