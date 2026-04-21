import { describe, it, expect, vi } from "vitest";

import { renderWithProviders, screen, userEvent } from "@/test/test-utils";
import SourceConfigForm from "@/pages/settings/SourceConfigForm";
import type { SourceConnectorDescriptor } from "@/lib/types";

const testConnector: SourceConnectorDescriptor = {
  id: "librarything",
  displayName: "LibraryThing",
  icon: "library",
  capabilities: ["one_shot_import", "test_connection"],
  settingsSchema: {
    type: "object",
    properties: {
      username: { type: "string", description: "Your LT username" },
      api_key: { type: "string", format: "password" },
      limit: { type: "integer" },
      verbose: { type: "boolean" },
    },
  },
};

describe("SourceConfigForm", () => {
  it("renders a field for each property with the right input types", () => {
    renderWithProviders(
      <SourceConfigForm
        connector={testConnector}
        onSubmit={vi.fn()}
        onCancel={vi.fn()}
      />,
    );
    // Label is always present first.
    expect(screen.getByLabelText(/^label$/i)).toBeInTheDocument();
    const username = screen.getByLabelText(/username/i) as HTMLInputElement;
    expect(username.type).toBe("text");
    const apiKey = screen.getByLabelText(/api_key/i) as HTMLInputElement;
    expect(apiKey.type).toBe("password");
    const limit = screen.getByLabelText(/limit/i) as HTMLInputElement;
    expect(limit.type).toBe("number");
    const verbose = screen.getByLabelText(/verbose/i) as HTMLInputElement;
    expect(verbose.type).toBe("checkbox");
  });

  it("submits label + gathered settings", async () => {
    const user = userEvent.setup();
    const onSubmit = vi.fn().mockResolvedValue(undefined);
    renderWithProviders(
      <SourceConfigForm
        connector={testConnector}
        onSubmit={onSubmit}
        onCancel={vi.fn()}
      />,
    );
    await user.type(screen.getByLabelText(/^label$/i), "My LT");
    await user.type(screen.getByLabelText(/username/i), "alice");
    await user.click(screen.getByRole("button", { name: /create/i }));
    expect(onSubmit).toHaveBeenCalledWith(
      "My LT",
      expect.objectContaining({ username: "alice" }),
    );
  });
});
