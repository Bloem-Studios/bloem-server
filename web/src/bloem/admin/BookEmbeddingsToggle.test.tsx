import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { BookEmbeddingsToggle, EMBED_BOOKS_ENABLED_KEY } from "./BookEmbeddingsToggle";

const adminContextMock = vi.fn();
const settingsFormMock = vi.fn();

vi.mock("@/contexts/AdminContextProvider", () => ({
  useOptionalAdminContext: () => adminContextMock(),
}));

vi.mock("@/hooks/useSettingsForm", () => ({
  useSettingsForm: (opts: unknown) => settingsFormMock(opts),
}));

describe("BookEmbeddingsToggle", () => {
  beforeEach(() => {
    adminContextMock.mockReset();
    settingsFormMock.mockReset();
  });

  it("renders nothing outside a platform admin context", () => {
    adminContextMock.mockReturnValue({ active: { scope: "organization" } });
    const { container } = render(<BookEmbeddingsToggle />);
    expect(container).toBeEmptyDOMElement();
    expect(settingsFormMock).not.toHaveBeenCalled();
  });

  it("renders the toggle for platform admins and saves changes", async () => {
    const user = userEvent.setup();
    const setValue = vi.fn();
    const save = vi.fn();
    const discard = vi.fn();

    adminContextMock.mockReturnValue({ active: { scope: "platform" } });
    settingsFormMock.mockReturnValue({
      isPending: false,
      isLoading: false,
      loadError: null,
      loaded: true,
      isSaving: false,
      getValue: () => "true",
      isDirty: () => true,
      setValue,
      save,
      discard,
    });

    render(<BookEmbeddingsToggle />);

    expect(settingsFormMock).toHaveBeenCalledWith({ keys: [EMBED_BOOKS_ENABLED_KEY] });
    const toggle = screen.getByRole("switch");
    expect(toggle).toHaveAttribute("aria-checked", "true");

    await user.click(toggle);
    expect(setValue).toHaveBeenCalledWith(EMBED_BOOKS_ENABLED_KEY, "false");

    await user.click(screen.getByRole("button", { name: "Save" }));
    expect(save).toHaveBeenCalledTimes(1);
  });
});
