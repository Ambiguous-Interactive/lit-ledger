import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { KV, KVList } from "@/components/ui/kv";

describe("KV", () => {
  it("renders semantic key/value rows", () => {
    render(
      <KVList aria-label="Availability" data-testid="kv-list">
        <KV label="Physical" value="1 of 2" />
        <KV label="Shelf" value={<span>Office</span>} mono valueTone="muted" />
      </KVList>,
    );

    const list = screen.getByTestId("kv-list");
    expect(list.tagName).toBe("DL");

    const rows = list.querySelectorAll(":scope > div");
    const terms = list.querySelectorAll("dt");
    const definitions = list.querySelectorAll("dd");
    expect(rows).toHaveLength(2);
    expect(terms).toHaveLength(2);
    expect(definitions).toHaveLength(2);
    expect(terms[0]).toHaveTextContent("Physical");
    expect(definitions[0]).toHaveTextContent("1 of 2");
    expect(terms[1]).toHaveTextContent("Shelf");
    expect(definitions[1]).toHaveTextContent("Office");
    expect(definitions[1]).toHaveClass("font-mono");
    expect(definitions[1]).toHaveClass("text-muted-foreground");
  });

  it("allows row and value class overrides", () => {
    render(
      <KVList>
        <KV
          label="Status"
          value="Ready"
          className="custom-row"
          valueClassName="custom-value"
          valueTone="success"
        />
      </KVList>,
    );

    const definition = screen.getByText("Ready");
    expect(definition.closest("div")).toHaveClass("custom-row");
    expect(definition).toHaveClass("custom-value", "text-success-text");
  });
});
