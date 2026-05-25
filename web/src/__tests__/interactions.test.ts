import userEvent from "@testing-library/user-event";

import { clickWhenEnabled, typeInto } from "@/test/interactions";

describe("test interaction helpers", () => {
  it("typeInto clears, types, and waits for the displayed value", async () => {
    const user = userEvent.setup();
    const input = document.createElement("input");
    input.value = "old";
    document.body.append(input);

    await typeInto(user, input, "new");

    expect(input.value).toBe("new");
  });

  it("typeInto fails fast for non-text-entry elements", async () => {
    const user = userEvent.setup();
    const div = document.createElement("div");
    div.setAttribute("aria-label", "Not editable");

    await expect(typeInto(user, div, "text")).rejects.toThrow(
      "typeInto: expected an <input> or <textarea>, but received Not editable.",
    );
  });

  it("clickWhenEnabled waits for disabled buttons before clicking", async () => {
    const user = userEvent.setup();
    const button = document.createElement("button");
    button.disabled = true;
    const clicks = vi.fn();
    button.addEventListener("click", clicks);
    document.body.append(button);

    setTimeout(() => {
      button.disabled = false;
    }, 10);

    await clickWhenEnabled(user, button);

    expect(clicks).toHaveBeenCalledTimes(1);
  });

  it("clickWhenEnabled treats aria-disabled controls as disabled", async () => {
    const user = userEvent.setup();
    const button = document.createElement("button");
    button.setAttribute("aria-disabled", "true");
    const clicks = vi.fn();
    button.addEventListener("click", clicks);
    document.body.append(button);

    setTimeout(() => {
      button.removeAttribute("aria-disabled");
    }, 10);

    await clickWhenEnabled(user, button);

    expect(clicks).toHaveBeenCalledTimes(1);
  });

  it("clickWhenEnabled fails fast for non-clickable elements", async () => {
    const user = userEvent.setup();
    const div = document.createElement("div");
    div.id = "plain-div";

    await expect(clickWhenEnabled(user, div)).rejects.toThrow(
      'clickWhenEnabled: expected a <button>, <a>, or role="button" control, but received plain-div.',
    );
  });
});
