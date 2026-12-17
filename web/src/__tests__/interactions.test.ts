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

  it("typeInto re-resolves a replaced input by id", async () => {
    const user = userEvent.setup();
    const stale = document.createElement("input");
    stale.id = "replaceable-input";
    document.body.append(stale);

    const replacement = document.createElement("input");
    replacement.id = stale.id;
    stale.replaceWith(replacement);

    await typeInto(user, stale, "new");

    expect(replacement.value).toBe("new");
  });

  it("typeInto accepts a locator callback for rerender-prone inputs", async () => {
    const user = userEvent.setup();
    const input = document.createElement("input");
    input.id = "located-input";
    document.body.append(input);

    await typeInto(
      user,
      () => document.getElementById("located-input") as HTMLInputElement,
      "new",
    );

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

  it("clickWhenEnabled re-resolves a replaced button by id", async () => {
    const user = userEvent.setup();
    const stale = document.createElement("button");
    stale.id = "replaceable-button";
    document.body.append(stale);

    const replacement = document.createElement("button");
    replacement.id = stale.id;
    const clicks = vi.fn();
    replacement.addEventListener("click", clicks);
    stale.replaceWith(replacement);

    await clickWhenEnabled(user, stale);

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
