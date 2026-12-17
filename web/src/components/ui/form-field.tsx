import {
  cloneElement,
  type ReactElement,
  type ReactNode,
  type AriaAttributes,
} from "react";

import { normalizeRenderableSlot } from "@/lib/renderable-slot";
import { cn } from "@/lib/utils";

type FormControlProps = {
  id?: string;
  required?: boolean;
  "aria-describedby"?: string;
  "aria-invalid"?: AriaAttributes["aria-invalid"];
};

export interface FormFieldProps {
  id: string;
  label: ReactNode;
  children: ReactElement<FormControlProps>;
  required?: boolean;
  description?: ReactNode;
  error?: ReactNode;
  className?: string;
}

function mergeIds(...values: Array<string | undefined>): string | undefined {
  const ids = values.flatMap((value) => value?.split(/\s+/) ?? []);
  const unique = ids.filter((id, index) => id && ids.indexOf(id) === index);
  return unique.length > 0 ? unique.join(" ") : undefined;
}

export function FormField({
  id,
  label,
  children,
  required = false,
  description,
  error,
  className,
}: FormFieldProps) {
  const renderedDescription = normalizeRenderableSlot(description);
  const renderedError = normalizeRenderableSlot(error);
  const descriptionId =
    renderedDescription !== null ? `${id}-description` : undefined;
  const errorId = renderedError !== null ? `${id}-error` : undefined;
  const isRequired = required || children.props.required === true;
  const describedBy = mergeIds(
    children.props["aria-describedby"],
    descriptionId,
    errorId,
  );

  return (
    <div
      data-form-field={id}
      className={cn("flex min-w-0 flex-col gap-1.5", className)}
    >
      <label htmlFor={id} className="text-sm font-medium text-foreground">
        {label}
        {isRequired ? (
          <>
            <span aria-hidden="true" className="ml-1 text-destructive">
              *
            </span>
            <span className="sr-only"> required</span>
          </>
        ) : null}
      </label>
      {renderedDescription !== null ? (
        <div id={descriptionId} className="text-xs text-muted-foreground">
          {renderedDescription}
        </div>
      ) : null}
      {cloneElement(children, {
        id,
        required: isRequired,
        "aria-describedby": describedBy,
        "aria-invalid":
          renderedError !== null ? true : children.props["aria-invalid"],
      })}
      {renderedError !== null ? (
        <div id={errorId} role="alert" className="text-xs text-destructive">
          {renderedError}
        </div>
      ) : null}
    </div>
  );
}
