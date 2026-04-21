/**
 * SourceConfigForm renders an input form for a SourceConnector based on
 * the connector's JSON Schema. The renderer supports a deliberately
 * minimal subset of JSON Schema needed by the connectors this repository
 * ships:
 *
 *   type: string   → text input
 *   type: password → <input type="password">  (via "format": "password")
 *   type: number / integer → numeric input
 *   type: boolean  → checkbox
 *
 * Deeper JSON-Schema features (oneOf / enum constraints / validation
 * messages) are out of scope. Connectors that need them should coerce
 * their settings server-side.
 */
import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import type { SourceConnectorDescriptor } from "@/lib/types";

interface PropertySchema {
  type?: string;
  description?: string;
  format?: string;
}

export interface SourceConfigFormProps {
  connector: SourceConnectorDescriptor;
  onSubmit: (label: string, settings: Record<string, unknown>) => Promise<void>;
  onCancel: () => void;
}

function extractProperties(
  schema: Record<string, unknown>,
): Record<string, PropertySchema> {
  const props = schema.properties;
  if (!props || typeof props !== "object") return {};
  return props as Record<string, PropertySchema>;
}

export default function SourceConfigForm({
  connector,
  onSubmit,
  onCancel,
}: SourceConfigFormProps) {
  const props = extractProperties(connector.settingsSchema);
  const [label, setLabel] = useState("");
  const [values, setValues] = useState<Record<string, unknown>>({});
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  function setField(key: string, v: unknown) {
    setValues((prev) => ({ ...prev, [key]: v }));
  }

  async function handleSubmit(e: React.FormEvent<HTMLFormElement>) {
    e.preventDefault();
    setSubmitting(true);
    setError(null);
    try {
      await onSubmit(label.trim(), values);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <form
      onSubmit={handleSubmit}
      aria-label={`${connector.displayName} configuration`}
      className="space-y-4"
    >
      <div className="space-y-1">
        <label htmlFor="source-config-label" className="text-sm font-medium">
          Label
        </label>
        <Input
          id="source-config-label"
          value={label}
          onChange={(e) => setLabel(e.target.value)}
          required
          placeholder="e.g. My LibraryThing account"
        />
      </div>

      {Object.entries(props).map(([key, schema]) => {
        const inputType =
          schema.format === "password"
            ? "password"
            : schema.type === "integer" || schema.type === "number"
              ? "number"
              : "text";
        if (schema.type === "boolean") {
          return (
            <label
              key={key}
              className="flex cursor-pointer items-center gap-2"
              htmlFor={`sc-${key}`}
            >
              <input
                id={`sc-${key}`}
                type="checkbox"
                checked={Boolean(values[key])}
                onChange={(e) => setField(key, e.target.checked)}
              />
              <span>
                {key}
                {schema.description && (
                  <span className="ml-2 text-xs text-muted-foreground">
                    {schema.description}
                  </span>
                )}
              </span>
            </label>
          );
        }
        return (
          <div key={key} className="space-y-1">
            <label htmlFor={`sc-${key}`} className="text-sm font-medium">
              {key}
            </label>
            <Input
              id={`sc-${key}`}
              type={inputType}
              value={(values[key] as string | number | undefined) ?? ""}
              onChange={(e) =>
                setField(
                  key,
                  inputType === "number"
                    ? e.target.valueAsNumber || 0
                    : e.target.value,
                )
              }
            />
            {schema.description && (
              <p className="text-xs text-muted-foreground">
                {schema.description}
              </p>
            )}
          </div>
        );
      })}

      {error && (
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
      )}

      <div className="flex justify-end gap-2">
        <Button type="button" variant="outline" onClick={onCancel}>
          Cancel
        </Button>
        <Button type="submit" disabled={submitting || !label.trim()}>
          Create
        </Button>
      </div>
    </form>
  );
}
