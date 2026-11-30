# How issue reporting works across organizations

Issue reporting is Silo's: a viewer reports a problem with a movie, series,
season or episode, and administrators work through the reports on the **Issues**
page. Bloem adds one thing, a switch for each organization. This page explains
who sees the reports and how the two switches work; the technical rules are in
the [For developers](#for-developers) section.

## Who sees the reports

1. **Viewers in every organization can report**, from a title's menu or from the
   player, about any title they can open. Silo checks that against the viewer's
   own libraries, so a viewer cannot report on another organization's titles.
2. **Reports go to platform staff.** The Issues page, its settings and any outside
   tracker it mirrors to are for accounts with the administrator role, which on
   Bloem is platform staff. Organization administrators do not see the Issues page.
3. **Viewers only see their own reports.** Reports of the same problem share one
   issue, but a viewer never sees anyone else's words.

## Two switches

1. **The platform switch** is Silo's own: **Issues settings** on the admin
   console. Turned off, nobody on the server can report.
2. **The organization switch** is Bloem's: the **Issue reporting** card on a
   platform organization's page. Turned off, that organization's viewers no longer
   see where to report, and the server refuses their new reports, comments and
   reopened issues. Other organizations are not affected.
3. A viewer can report only while both switches are on. Both start on: an
   organization nobody has set reports.
4. Turning an organization off keeps its viewers' earlier reports. They can still
   read them, mark them resolved or withdraw them.

## For developers

| On this page | In the code and API |
| --- | --- |
| Platform switch | Silo's `issue_settings.enabled` (`internal/issues`) |
| Organization switch | `bloem_organization_issue_reporting` (`internal/issuereporting`); no row means on |
| Issue reporting card | `GET`/`PUT /api/bloem/v2/admin/platform/organizations/{id}/issue-reporting`, platform administrative context |
| Where the switch applies | `bloemIssueReportingGate` (`internal/apiv2/bloem_issue_reporting_gate.go`), run from `bloemContentGate` |

- **The gate runs after Silo's class gates**, on Silo's viewer issue operations
  only. For a viewer whose acting organization is switched off, `getIssueStatus`
  answers `state: disabled` with `allowed: false`, which hides reporting in
  Silo's web app and in any client that reads the capability. `createIssueReport`,
  `addIssueReportComment` and `reopenIssueReport` answer the same
  `capability_disabled` problem Silo returns while its platform switch is off.
- **Everything else is Silo's.** Listing and reading a viewer's own reports,
  resolving and withdrawing them, the admin queue and the tracker settings pass
  through unchanged. A request without a tenant follows Silo's platform switch
  alone.
- **A failed read of the switch fails closed** with a 500, so a database error
  never lets a switched-off organization report.
- **The admin routes stay platform staff only** because Silo's Issues admin
  operations are `ClassActingAdmin`, which needs the administrator role on the
  account; Bloem gives that role to platform staff, not to organization
  administrators.
- **Backups** restore the switch with its organization (`bloemRestoredDataTables`).
