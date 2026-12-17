import * as React from "react";

interface BannerProps {
  description?: React.ReactNode;
}

export const Banner = React.forwardRef<HTMLDivElement, BannerProps>(
  function Banner({ description }, ref) {
    return (
      <div ref={ref}>
        <p>{description}</p>
      </div>
    );
  },
);
