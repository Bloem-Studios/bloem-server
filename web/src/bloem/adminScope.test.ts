import { describe, expect, it } from "vitest";
import type { AdminContextValue } from "@/api/bloemTypes";
import { adminPathRequiresPlatform, platformAdminScope } from "./adminScope";

describe("adminPathRequiresPlatform", () => {
  it("requires platform scope for dashboard, video requests, and unknown pages", () => {
    expect(adminPathRequiresPlatform("/admin")).toBe(true);
    expect(adminPathRequiresPlatform("/admin/")).toBe(true);
    expect(adminPathRequiresPlatform("/admin/requests")).toBe(true);
    expect(adminPathRequiresPlatform("/admin/requests", "")).toBe(true);
    expect(adminPathRequiresPlatform("/admin/requests", "?kind=video")).toBe(true);
    expect(adminPathRequiresPlatform("/admin/requests?kind=video")).toBe(true);
    expect(adminPathRequiresPlatform("/admin/requests/settings", "?kind=ebook")).toBe(true);
    expect(adminPathRequiresPlatform("/admin/organizations-report")).toBe(true);
  });

  it("allows organization and context routes without the platform guard", () => {
    expect(adminPathRequiresPlatform("/admin/organization")).toBe(false);
    expect(adminPathRequiresPlatform("/admin/ORGANIZATION/people")).toBe(false);
    expect(adminPathRequiresPlatform("/admin/context")).toBe(false);
  });

  it("allows ebook and audiobook request queues in organization scope without deadlocking", () => {
    expect(adminPathRequiresPlatform("/admin/requests", "?kind=ebook")).toBe(false);
    expect(adminPathRequiresPlatform("/admin/requests", "?kind=audiobook")).toBe(false);
    expect(adminPathRequiresPlatform("/admin/requests/", "?kind=ebook")).toBe(false);
    expect(adminPathRequiresPlatform("/admin/REQUESTS", "?tab=1&kind=audiobook")).toBe(false);
    expect(adminPathRequiresPlatform("/admin/requests?kind=ebook")).toBe(false);
    expect(adminPathRequiresPlatform("/admin/requests?kind=audiobook")).toBe(false);
  });
});

describe("platformAdminScope", () => {
  it("treats null context and platform context as platform scope", () => {
    expect(platformAdminScope(null)).toBe(true);
    const platform = { active: { scope: "platform" } } as AdminContextValue;
    const organization = { active: { scope: "organization" } } as AdminContextValue;
    expect(platformAdminScope(platform)).toBe(true);
    expect(platformAdminScope(organization)).toBe(false);
  });
});
