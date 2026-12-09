# Organizations and administration API

> **Generated** by `scripts/bloem/api-topic-docs.py` from
> [`contracts/api/bloem/v2/openapi.json`](../../../contracts/api/bloem/v2/openapi.json).
> Do not edit by hand: change the handler's OpenAPI declaration, run `make bloem-openapi`, then
> the script. Shared conventions, credentials and the error body are on the [index](README.md).

Administrative contexts, organization administration (people, groups, invitations, libraries, grants, audit and policy decisions), the platform's organization lifecycle and reports, the storefront's reseller organizations (tenants) and their members, and an account's profiles, devices and sign-in sessions.

For the plain-language picture, read the [Organizations and administration explainer](../../architecture/bloem-organizations.md). The invariants are in:

- [Multitenant administration](../../architecture/multitenant-administration.md)
- [Resource tenancy foundation](../../architecture/resource-tenancy-foundation.md)
- [OPA tenant authorization](../../architecture/opa-tenant-authorization.md)
- [Lifecycle safety](../../architecture/bloem-lifecycle-safety.md)

## Operations (142)

| Method and path | Summary |
| --- | --- |
| [`GET /api/bloem/v2/admin/organization/activity`](#get-apibloemv2adminorganizationactivity) | Page the selected organization's sanitized activity and entitlement audit. |
| [`PUT /api/bloem/v2/admin/organization/entitlements/{folder_id}`](#put-apibloemv2adminorganizationentitlementsfolder_id) | Set an organization library entitlement status. |
| [`DELETE /api/bloem/v2/admin/organization/entitlements/{folder_id}`](#delete-apibloemv2adminorganizationentitlementsfolder_id) | Remove an organization library entitlement. |
| [`GET /api/bloem/v2/admin/organization/groups/`](#get-apibloemv2adminorganizationgroups) | List access groups in the selected organization. |
| [`POST /api/bloem/v2/admin/organization/groups/`](#post-apibloemv2adminorganizationgroups) | Create an organization access group. |
| [`GET /api/bloem/v2/admin/organization/groups/{id}`](#get-apibloemv2adminorganizationgroupsid) | Read one organization access group. |
| [`PUT /api/bloem/v2/admin/organization/groups/{id}`](#put-apibloemv2adminorganizationgroupsid) | Update an organization access group. |
| [`DELETE /api/bloem/v2/admin/organization/groups/{id}`](#delete-apibloemv2adminorganizationgroupsid) | Delete an organization access group and report its impact. |
| [`GET /api/bloem/v2/admin/organization/invitations`](#get-apibloemv2adminorganizationinvitations) | List invitation metadata without claim tokens. |
| [`POST /api/bloem/v2/admin/organization/invitations`](#post-apibloemv2adminorganizationinvitations) | Create a user invitation and disclose its claim token once. |
| [`DELETE /api/bloem/v2/admin/organization/invitations/{id}`](#delete-apibloemv2adminorganizationinvitationsid) | Revoke an unaccepted, unrevoked user invitation in the selected organization. |
| [`POST /api/bloem/v2/admin/organization/invitations/{id}/resend`](#post-apibloemv2adminorganizationinvitationsidresend) | Rotate an unaccepted, unrevoked user invitation and return its new claim token once. |
| [`GET /api/bloem/v2/admin/organization/libraries`](#get-apibloemv2adminorganizationlibraries) | List the organization library entitlement projection. |
| [`POST /api/bloem/v2/admin/organization/live/ticket`](#post-apibloemv2adminorganizationliveticket) | Mint a single-use ticket for the organization live socket. |
| [`GET /api/bloem/v2/admin/organization/overview`](#get-apibloemv2adminorganizationoverview) | Read the selected organization overview. |
| [`GET /api/bloem/v2/admin/organization/people/`](#get-apibloemv2adminorganizationpeople) | Page organization people and their profiles. |
| [`POST /api/bloem/v2/admin/organization/people/bulk-jobs`](#post-apibloemv2adminorganizationpeoplebulk-jobs) | Enqueue a people bulk mutation. |
| [`GET /api/bloem/v2/admin/organization/people/bulk-jobs/{job_id}`](#get-apibloemv2adminorganizationpeoplebulk-jobsjob_id) | Read progress and per-record results of a people job. |
| [`POST /api/bloem/v2/admin/organization/people/policy-jobs`](#post-apibloemv2adminorganizationpeoplepolicy-jobs) | Enqueue a confirmed people policy command. |
| [`GET /api/bloem/v2/admin/organization/people/policy-jobs/{job_id}`](#get-apibloemv2adminorganizationpeoplepolicy-jobsjob_id) | Read progress and per-record results of a people job. |
| [`POST /api/bloem/v2/admin/organization/people/policy-jobs/{job_id}/cancel`](#post-apibloemv2adminorganizationpeoplepolicy-jobsjob_idcancel) | Cancel an eligible people policy job. |
| [`POST /api/bloem/v2/admin/organization/people/policy-previews`](#post-apibloemv2adminorganizationpeoplepolicy-previews) | Preview a policy command and obtain a bound confirmation token. |
| [`POST /api/bloem/v2/admin/organization/people/selections`](#post-apibloemv2adminorganizationpeopleselections) | Create an immutable expiring selection from people filters. |
| [`GET /api/bloem/v2/admin/organization/people/{account_id}/`](#get-apibloemv2adminorganizationpeopleaccount_id) | Read an organization person and profile summary. |
| [`GET /api/bloem/v2/admin/organization/people/{account_id}/devices`](#get-apibloemv2adminorganizationpeopleaccount_iddevices) | List the devices a member's profiles have used. |
| [`DELETE /api/bloem/v2/admin/organization/people/{account_id}/devices/{device_id}`](#delete-apibloemv2adminorganizationpeopleaccount_iddevicesdevice_id) | Sign a member out of one device. |
| [`PATCH /api/bloem/v2/admin/organization/people/{account_id}/memberships/current`](#patch-apibloemv2adminorganizationpeopleaccount_idmembershipscurrent) | Change an organization person membership status. |
| [`POST /api/bloem/v2/admin/organization/people/{account_id}/password-reset`](#post-apibloemv2adminorganizationpeopleaccount_idpassword-reset) | Issue a single-use password reset link for a member. |
| [`POST /api/bloem/v2/admin/organization/people/{account_id}/profiles`](#post-apibloemv2adminorganizationpeopleaccount_idprofiles) | Add a profile to a member. |
| [`PATCH /api/bloem/v2/admin/organization/people/{account_id}/profiles/{profile_id}`](#patch-apibloemv2adminorganizationpeopleaccount_idprofilesprofile_id) | Assign an organization person profile to an access group. |
| [`DELETE /api/bloem/v2/admin/organization/people/{account_id}/profiles/{profile_id}`](#delete-apibloemv2adminorganizationpeopleaccount_idprofilesprofile_id) | Remove a member's profile. |
| [`PATCH /api/bloem/v2/admin/organization/people/{account_id}/profiles/{profile_id}/details`](#patch-apibloemv2adminorganizationpeopleaccount_idprofilesprofile_iddetails) | Rename a member's profile. |
| [`DELETE /api/bloem/v2/admin/organization/people/{account_id}/profiles/{profile_id}/pin`](#delete-apibloemv2adminorganizationpeopleaccount_idprofilesprofile_idpin) | Clear a member's forgotten profile PIN. |
| [`GET /api/bloem/v2/admin/organization/people/{account_id}/sessions`](#get-apibloemv2adminorganizationpeopleaccount_idsessions) | List a member's live sessions. |
| [`DELETE /api/bloem/v2/admin/organization/people/{account_id}/sessions`](#delete-apibloemv2adminorganizationpeopleaccount_idsessions) | Sign a member out everywhere. |
| [`DELETE /api/bloem/v2/admin/organization/people/{account_id}/sessions/{session_id}`](#delete-apibloemv2adminorganizationpeopleaccount_idsessionssession_id) | Sign a member out of one session. |
| [`GET /api/bloem/v2/admin/organization/policy-decisions`](#get-apibloemv2adminorganizationpolicy-decisions) | Page sanitized organization policy decision explanations. |
| [`GET /api/bloem/v2/admin/organization/policy-decisions/{id}`](#get-apibloemv2adminorganizationpolicy-decisionsid) | Read a sanitized organization policy decision explanation. |
| [`GET /api/bloem/v2/admin/organization/streams`](#get-apibloemv2adminorganizationstreams) | List the organization's live streams. |
| [`POST /api/bloem/v2/admin/organization/streams/{session_id}/message`](#post-apibloemv2adminorganizationstreamssession_idmessage) | Show a message on one of the organization's streams. |
| [`POST /api/bloem/v2/admin/organization/streams/{session_id}/stop`](#post-apibloemv2adminorganizationstreamssession_idstop) | Stop one of the organization's streams. |
| [`DELETE /api/bloem/v2/admin/organization/support-access`](#delete-apibloemv2adminorganizationsupport-access) | End the break-glass support access this pass was opened under. |
| [`GET /api/bloem/v2/admin/organization/support-capabilities`](#get-apibloemv2adminorganizationsupport-capabilities) | Say which support operations this server can serve. |
| [`POST /api/bloem/v2/admin/platform/accounts`](#post-apibloemv2adminplatformaccounts) | Create an account, optionally on a plan. |
| [`PUT /api/bloem/v2/admin/platform/accounts/{account_id}`](#put-apibloemv2adminplatformaccountsaccount_id) | Update an account, optionally moving it to a plan. |
| [`GET /api/bloem/v2/admin/platform/accounts/{account_id}/auth-sessions`](#get-apibloemv2adminplatformaccountsaccount_idauth-sessions) | List an account's sign-in sessions. |
| [`DELETE /api/bloem/v2/admin/platform/accounts/{account_id}/auth-sessions`](#delete-apibloemv2adminplatformaccountsaccount_idauth-sessions) | End every sign-in session of an account. |
| [`DELETE /api/bloem/v2/admin/platform/accounts/{account_id}/auth-sessions/{session_id}`](#delete-apibloemv2adminplatformaccountsaccount_idauth-sessionssession_id) | End one of an account's sign-in sessions. |
| [`GET /api/bloem/v2/admin/platform/accounts/{account_id}/devices`](#get-apibloemv2adminplatformaccountsaccount_iddevices) | List an account's devices. |
| [`DELETE /api/bloem/v2/admin/platform/accounts/{account_id}/devices/{device_id}`](#delete-apibloemv2adminplatformaccountsaccount_iddevicesdevice_id) | Remove an account's device. |
| [`GET /api/bloem/v2/admin/platform/accounts/{account_id}/household-login-cap`](#get-apibloemv2adminplatformaccountsaccount_idhousehold-login-cap) | Read a household's login cap and its logins now. |
| [`PUT /api/bloem/v2/admin/platform/accounts/{account_id}/household-login-cap`](#put-apibloemv2adminplatformaccountsaccount_idhousehold-login-cap) | Set a household's login cap on its main account. |
| [`DELETE /api/bloem/v2/admin/platform/accounts/{account_id}/household-login-cap`](#delete-apibloemv2adminplatformaccountsaccount_idhousehold-login-cap) | Remove a household's login cap. |
| [`GET /api/bloem/v2/admin/platform/accounts/{account_id}/household-pool`](#get-apibloemv2adminplatformaccountsaccount_idhousehold-pool) | Read a household's shared pool and what it uses now. |
| [`PUT /api/bloem/v2/admin/platform/accounts/{account_id}/household-pool`](#put-apibloemv2adminplatformaccountsaccount_idhousehold-pool) | Set a household's shared pool on its main account. |
| [`DELETE /api/bloem/v2/admin/platform/accounts/{account_id}/household-pool`](#delete-apibloemv2adminplatformaccountsaccount_idhousehold-pool) | Remove a household's shared pool. |
| [`GET /api/bloem/v2/admin/platform/accounts/{account_id}/logins`](#get-apibloemv2adminplatformaccountsaccount_idlogins) | List an account's household logins. |
| [`POST /api/bloem/v2/admin/platform/accounts/{account_id}/logins`](#post-apibloemv2adminplatformaccountsaccount_idlogins) | Create a household login for an account. |
| [`POST /api/bloem/v2/admin/platform/accounts/{account_id}/logins/move-profile`](#post-apibloemv2adminplatformaccountsaccount_idloginsmove-profile) | Give one of an account's profiles a household login of its own. |
| [`POST /api/bloem/v2/admin/platform/accounts/{account_id}/logins/{login_id}/move-to-main`](#post-apibloemv2adminplatformaccountsaccount_idloginslogin_idmove-to-main) | Make a household login's profiles the main account's again and delete the login. |
| [`GET /api/bloem/v2/admin/platform/accounts/{account_id}/profiles`](#get-apibloemv2adminplatformaccountsaccount_idprofiles) | List an account's profiles. |
| [`POST /api/bloem/v2/admin/platform/accounts/{account_id}/profiles`](#post-apibloemv2adminplatformaccountsaccount_idprofiles) | Create a profile for an account. |
| [`PUT /api/bloem/v2/admin/platform/accounts/{account_id}/profiles/{profile_id}`](#put-apibloemv2adminplatformaccountsaccount_idprofilesprofile_id) | Change an account's profile. |
| [`DELETE /api/bloem/v2/admin/platform/accounts/{account_id}/profiles/{profile_id}`](#delete-apibloemv2adminplatformaccountsaccount_idprofilesprofile_id) | Delete an account's profile. |
| [`GET /api/bloem/v2/admin/platform/library-figures`](#get-apibloemv2adminplatformlibrary-figures) | Read item counts for every library. |
| [`GET /api/bloem/v2/admin/platform/new-arrivals`](#get-apibloemv2adminplatformnew-arrivals) | List recent additions to libraries. |
| [`GET /api/bloem/v2/admin/platform/organizations/`](#get-apibloemv2adminplatformorganizations) | Page organizations with current summary counts. |
| [`POST /api/bloem/v2/admin/platform/organizations/`](#post-apibloemv2adminplatformorganizations) | Create an organization for an existing owner account. |
| [`GET /api/bloem/v2/admin/platform/organizations/{id}/`](#get-apibloemv2adminplatformorganizationsid) | Read an organization summary. |
| [`PATCH /api/bloem/v2/admin/platform/organizations/{id}/`](#patch-apibloemv2adminplatformorganizationsid) | Change organization name or slug. |
| [`GET /api/bloem/v2/admin/platform/organizations/{id}/adult-entitlement`](#get-apibloemv2adminplatformorganizationsidadult-entitlement) | Read whether an organization is entitled to the federated adult bridge. |
| [`PUT /api/bloem/v2/admin/platform/organizations/{id}/adult-entitlement`](#put-apibloemv2adminplatformorganizationsidadult-entitlement) | Enable or disable an organization's federated adult bridge entitlement. |
| [`GET /api/bloem/v2/admin/platform/organizations/{id}/branding`](#get-apibloemv2adminplatformorganizationsidbranding) | Read an organization's branding. |
| [`PUT /api/bloem/v2/admin/platform/organizations/{id}/branding`](#put-apibloemv2adminplatformorganizationsidbranding) | Change an organization's branding. |
| [`PUT /api/bloem/v2/admin/platform/organizations/{id}/branding/assets/{kind}`](#put-apibloemv2adminplatformorganizationsidbrandingassetskind) | Upload an organization's branding image. |
| [`DELETE /api/bloem/v2/admin/platform/organizations/{id}/branding/assets/{kind}`](#delete-apibloemv2adminplatformorganizationsidbrandingassetskind) | Remove an organization's branding image. |
| [`GET /api/bloem/v2/admin/platform/organizations/{id}/domains`](#get-apibloemv2adminplatformorganizationsiddomains) | List an organization's registered domains. |
| [`POST /api/bloem/v2/admin/platform/organizations/{id}/domains`](#post-apibloemv2adminplatformorganizationsiddomains) | Register a domain to an organization. |
| [`DELETE /api/bloem/v2/admin/platform/organizations/{id}/domains/{host}`](#delete-apibloemv2adminplatformorganizationsiddomainshost) | Unregister a domain from an organization. |
| [`PUT /api/bloem/v2/admin/platform/organizations/{id}/domains/{host}/primary`](#put-apibloemv2adminplatformorganizationsiddomainshostprimary) | Make a domain the organization's primary. |
| [`GET /api/bloem/v2/admin/platform/organizations/{id}/entitlement`](#get-apibloemv2adminplatformorganizationsidentitlement) | Read the managed organization entitlement. |
| [`POST /api/bloem/v2/admin/platform/organizations/{id}/entitlement/apply`](#post-apibloemv2adminplatformorganizationsidentitlementapply) | Apply a pinned entitlement template. |
| [`GET /api/bloem/v2/admin/platform/organizations/{id}/entitlement/audit`](#get-apibloemv2adminplatformorganizationsidentitlementaudit) | Read organization entitlement audit history. |
| [`POST /api/bloem/v2/admin/platform/organizations/{id}/entitlement/dry-run`](#post-apibloemv2adminplatformorganizationsidentitlementdry-run) | Preview a pinned entitlement template. |
| [`GET /api/bloem/v2/admin/platform/organizations/{id}/issue-reporting`](#get-apibloemv2adminplatformorganizationsidissue-reporting) | Read whether an organization's viewers may report issues. |
| [`PUT /api/bloem/v2/admin/platform/organizations/{id}/issue-reporting`](#put-apibloemv2adminplatformorganizationsidissue-reporting) | Turn an organization's issue reporting on or off. |
| [`GET /api/bloem/v2/admin/platform/organizations/{id}/libraries`](#get-apibloemv2adminplatformorganizationsidlibraries) | List platform libraries and their grant status for an organization. |
| [`PUT /api/bloem/v2/admin/platform/organizations/{id}/libraries/{folder_id}`](#put-apibloemv2adminplatformorganizationsidlibrariesfolder_id) | Grant a platform-owned library to an organization. |
| [`DELETE /api/bloem/v2/admin/platform/organizations/{id}/libraries/{folder_id}`](#delete-apibloemv2adminplatformorganizationsidlibrariesfolder_id) | Revoke a platform-owned library from an organization. |
| [`PATCH /api/bloem/v2/admin/platform/organizations/{id}/limits`](#patch-apibloemv2adminplatformorganizationsidlimits) | Change seats and shared conversions for any organization. |
| [`GET /api/bloem/v2/admin/platform/organizations/{id}/memberships`](#get-apibloemv2adminplatformorganizationsidmemberships) | Page an organization membership directory. |
| [`POST /api/bloem/v2/admin/platform/organizations/{id}/memberships`](#post-apibloemv2adminplatformorganizationsidmemberships) | Create an organization membership for an existing account. |
| [`PATCH /api/bloem/v2/admin/platform/organizations/{id}/memberships/{membership_id}`](#patch-apibloemv2adminplatformorganizationsidmembershipsmembership_id) | Change a membership role or status. |
| [`POST /api/bloem/v2/admin/platform/organizations/{id}/reactivate`](#post-apibloemv2adminplatformorganizationsidreactivate) | Reactivate an organization. |
| [`POST /api/bloem/v2/admin/platform/organizations/{id}/suspend`](#post-apibloemv2adminplatformorganizationsidsuspend) | Suspend an organization. |
| [`POST /api/bloem/v2/admin/platform/organizations/{id}/transfer-ownership`](#post-apibloemv2adminplatformorganizationsidtransfer-ownership) | Transfer ownership after explicit confirmation and reauthentication. |
| [`GET /api/bloem/v2/admin/platform/organizations/{organization_id}/accounts/{account_id}/entitlement`](#get-apibloemv2adminplatformorganizationsorganization_idaccountsaccount_identitlement) | Read authoritative account and profile entitlement policies. |
| [`POST /api/bloem/v2/admin/platform/organizations/{organization_id}/entitlement-bulk/policy-jobs`](#post-apibloemv2adminplatformorganizationsorganization_identitlement-bulkpolicy-jobs) | Enqueue a confirmed bulk entitlement policy job. |
| [`GET /api/bloem/v2/admin/platform/organizations/{organization_id}/entitlement-bulk/policy-jobs/{job_id}`](#get-apibloemv2adminplatformorganizationsorganization_identitlement-bulkpolicy-jobsjob_id) | Read a bulk entitlement policy job. |
| [`POST /api/bloem/v2/admin/platform/organizations/{organization_id}/entitlement-bulk/policy-jobs/{job_id}/cancel`](#post-apibloemv2adminplatformorganizationsorganization_identitlement-bulkpolicy-jobsjob_idcancel) | Cancel an eligible bulk entitlement policy job. |
| [`POST /api/bloem/v2/admin/platform/organizations/{organization_id}/entitlement-bulk/policy-previews`](#post-apibloemv2adminplatformorganizationsorganization_identitlement-bulkpolicy-previews) | Create a selection and preview a bulk policy command. |
| [`GET /api/bloem/v2/admin/platform/organizations/{organization_id}/entitlement-cohorts`](#get-apibloemv2adminplatformorganizationsorganization_identitlement-cohorts) | List organization entitlement cohorts. |
| [`GET /api/bloem/v2/admin/platform/organizations/{organization_id}/entitlement-cohorts/{cohort_id}`](#get-apibloemv2adminplatformorganizationsorganization_identitlement-cohortscohort_id) | Read one organization entitlement cohort. |
| [`POST /api/bloem/v2/admin/platform/organizations/{organization_id}/entitlement-snapshots`](#post-apibloemv2adminplatformorganizationsorganization_identitlement-snapshots) | Read bounded account policy snapshots in one observation. |
| [`GET /api/bloem/v2/admin/platform/tenants`](#get-apibloemv2adminplatformtenants) | List reseller organizations with live usage. |
| [`POST /api/bloem/v2/admin/platform/tenants`](#post-apibloemv2adminplatformtenants) | Create a reseller organization. |
| [`GET /api/bloem/v2/admin/platform/tenants/{id}`](#get-apibloemv2adminplatformtenantsid) | Read one reseller organization. |
| [`DELETE /api/bloem/v2/admin/platform/tenants/{id}`](#delete-apibloemv2adminplatformtenantsid) | Retire a reseller organization. |
| [`GET /api/bloem/v2/admin/platform/tenants/{id}/branding`](#get-apibloemv2adminplatformtenantsidbranding) | Read an organization's branding. |
| [`PUT /api/bloem/v2/admin/platform/tenants/{id}/branding`](#put-apibloemv2adminplatformtenantsidbranding) | Change an organization's branding. |
| [`PUT /api/bloem/v2/admin/platform/tenants/{id}/branding/assets/{kind}`](#put-apibloemv2adminplatformtenantsidbrandingassetskind) | Upload an organization's branding image. |
| [`DELETE /api/bloem/v2/admin/platform/tenants/{id}/branding/assets/{kind}`](#delete-apibloemv2adminplatformtenantsidbrandingassetskind) | Remove an organization's branding image. |
| [`GET /api/bloem/v2/admin/platform/tenants/{id}/domains`](#get-apibloemv2adminplatformtenantsiddomains) | List an organization's domains. |
| [`POST /api/bloem/v2/admin/platform/tenants/{id}/domains`](#post-apibloemv2adminplatformtenantsiddomains) | Register a domain to an organization. |
| [`DELETE /api/bloem/v2/admin/platform/tenants/{id}/domains/{host}`](#delete-apibloemv2adminplatformtenantsiddomainshost) | Unregister a domain. |
| [`PUT /api/bloem/v2/admin/platform/tenants/{id}/domains/{host}/primary`](#put-apibloemv2adminplatformtenantsiddomainshostprimary) | Make a domain the organization's primary. |
| [`POST /api/bloem/v2/admin/platform/tenants/{id}/freeze`](#post-apibloemv2adminplatformtenantsidfreeze) | Suspend a reseller organization. |
| [`PATCH /api/bloem/v2/admin/platform/tenants/{id}/limits`](#patch-apibloemv2adminplatformtenantsidlimits) | Change seats and shared conversions. |
| [`POST /api/bloem/v2/admin/platform/tenants/{id}/thaw`](#post-apibloemv2adminplatformtenantsidthaw) | Lift an administrative suspension. |
| [`GET /api/bloem/v2/admin/platform/tenants/{tenant_id}/members`](#get-apibloemv2adminplatformtenantstenant_idmembers) | List a reseller organization's members. |
| [`POST /api/bloem/v2/admin/platform/tenants/{tenant_id}/members`](#post-apibloemv2adminplatformtenantstenant_idmembers) | Add a member account to a reseller organization. |
| [`GET /api/bloem/v2/admin/platform/tenants/{tenant_id}/members/{user_id}`](#get-apibloemv2adminplatformtenantstenant_idmembersuser_id) | Read one member. |
| [`PUT /api/bloem/v2/admin/platform/tenants/{tenant_id}/members/{user_id}`](#put-apibloemv2adminplatformtenantstenant_idmembersuser_id) | Change a member's username or email. |
| [`DELETE /api/bloem/v2/admin/platform/tenants/{tenant_id}/members/{user_id}`](#delete-apibloemv2adminplatformtenantstenant_idmembersuser_id) | Remove a member. |
| [`GET /api/bloem/v2/admin/platform/tenants/{tenant_id}/members/{user_id}/auth-sessions`](#get-apibloemv2adminplatformtenantstenant_idmembersuser_idauth-sessions) | List a member's sign-in sessions. |
| [`DELETE /api/bloem/v2/admin/platform/tenants/{tenant_id}/members/{user_id}/auth-sessions`](#delete-apibloemv2adminplatformtenantstenant_idmembersuser_idauth-sessions) | End every sign-in session of a member. |
| [`DELETE /api/bloem/v2/admin/platform/tenants/{tenant_id}/members/{user_id}/auth-sessions/{session_id}`](#delete-apibloemv2adminplatformtenantstenant_idmembersuser_idauth-sessionssession_id) | End one of a member's sign-in sessions. |
| [`GET /api/bloem/v2/admin/platform/tenants/{tenant_id}/members/{user_id}/devices`](#get-apibloemv2adminplatformtenantstenant_idmembersuser_iddevices) | List a member's devices. |
| [`DELETE /api/bloem/v2/admin/platform/tenants/{tenant_id}/members/{user_id}/devices/{device_id}`](#delete-apibloemv2adminplatformtenantstenant_idmembersuser_iddevicesdevice_id) | Remove a member's device. |
| [`GET /api/bloem/v2/admin/platform/tenants/{tenant_id}/members/{user_id}/profiles`](#get-apibloemv2adminplatformtenantstenant_idmembersuser_idprofiles) | List a member's profiles. |
| [`POST /api/bloem/v2/admin/platform/tenants/{tenant_id}/members/{user_id}/profiles`](#post-apibloemv2adminplatformtenantstenant_idmembersuser_idprofiles) | Create a profile for a member. |
| [`PUT /api/bloem/v2/admin/platform/tenants/{tenant_id}/members/{user_id}/profiles/{profile_id}`](#put-apibloemv2adminplatformtenantstenant_idmembersuser_idprofilesprofile_id) | Change a member's profile. |
| [`DELETE /api/bloem/v2/admin/platform/tenants/{tenant_id}/members/{user_id}/profiles/{profile_id}`](#delete-apibloemv2adminplatformtenantstenant_idmembersuser_idprofilesprofile_id) | Delete a member's profile. |
| [`POST /api/bloem/v2/admin/platform/tenants/{tenant_id}/members/{user_id}/reset-password`](#post-apibloemv2adminplatformtenantstenant_idmembersuser_idreset-password) | Set a member's password. |
| [`POST /api/bloem/v2/admin/platform/tenants/{tenant_id}/members/{user_id}/resume`](#post-apibloemv2adminplatformtenantstenant_idmembersuser_idresume) | Resume a suspended member's account. |
| [`POST /api/bloem/v2/admin/platform/tenants/{tenant_id}/members/{user_id}/suspend`](#post-apibloemv2adminplatformtenantstenant_idmembersuser_idsuspend) | Suspend a member's account. |
| [`GET /api/bloem/v2/admin/search/mirror`](#get-apibloemv2adminsearchmirror) | Read the search mirror's status. |
| [`POST /api/bloem/v2/admin/session`](#post-apibloemv2adminsession) | Exchange a login session for a scoped administrative context. |
| [`DELETE /api/bloem/v2/admin/session`](#delete-apibloemv2adminsession) | Clear the caller's administrative context session cookie. |
| [`POST /api/bloem/v2/admin/session/refresh`](#post-apibloemv2adminsessionrefresh) | Refresh an active scoped administrative context token. |
| [`GET /api/bloem/v2/organization/live/ws`](#get-apibloemv2organizationlivews) | Open the organization live socket with a ticket. |
| [`GET /api/bloem/v2/organizations`](#get-apibloemv2organizations) | The organizations this account belongs to. |

## Reference

### `GET /api/bloem/v2/admin/organization/activity`

Page the selected organization's sanitized activity and entitlement audit.

Operation ID: `listBloemOrganizationActivity`.
Credentials: `bloemOrganizationContext`.

Requires an organization-scoped administrative-context token matching the resolved account, organization and membership. The originating session, current authority and policy/security revisions are revalidated on each request. No organization path or header can broaden this scope. Returns at most 50 events ordered newest first by created_at, source and id. next_cursor is omitted on the last page. Events exclude before/after documents and credential data.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `cursor` | query | string |  | Opaque next_cursor from the previous page. Omit for the newest events; invalid cursors return 400 invalid_cursor. |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`OrganizationAuditPage`](#organizationauditpage) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_cursor: the cursor is malformed or longer than 1024 characters; reload the audit list to reset pagination. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `PUT /api/bloem/v2/admin/organization/entitlements/{folder_id}`

Set an organization library entitlement status.

Operation ID: `updateBloemOrganizationLibraryEntitlement`.
Credentials: `bloemOrganizationContext`.

Requires the selected organization administrative context. Current account, login session, membership and policy/security revisions are revalidated; resource IDs cannot expand organization scope. JSON decoding rejects unknown fields, trailing JSON and bodies exceeding 32 KiB. expected_revision fields are JSON preconditions; these handlers do not use If-Match. expected_revision is the entitlement security_revision returned by the libraries projection. On conflict, current_revision contains the organization policy revision; reload the libraries projection for the entitlement revision.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `folder_id` | path | integer (int64) | yes |  |

Request body (required, `application/json`): [`BloemOrganizationEntitlementUpdate`](#bloemorganizationentitlementupdate).

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemOrganizationEntitlementResponse`](#bloemorganizationentitlementresponse) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: invalid JSON, unknown fields, trailing JSON or an administrative body exceeding 32 KiB. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: folder_id is not a positive integer, or the library entitlement is absent or hidden from the organization. |
| 409 | [`BloemNativeRevisionConflict`](#bloemnativerevisionconflict) | authorization_state_changed: expected_revision is not the entitlement's security_revision; current_revision carries the organization policy revision. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed (fields.request): expected_revision is not positive or status is not active or suspended. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `DELETE /api/bloem/v2/admin/organization/entitlements/{folder_id}`

Remove an organization library entitlement.

Operation ID: `deleteBloemOrganizationLibraryEntitlement`.
Credentials: `bloemOrganizationContext`.

Requires the selected organization administrative context. Current account, login session, membership and policy/security revisions are revalidated; resource IDs cannot expand organization scope. JSON decoding rejects unknown fields, trailing JSON and bodies exceeding 32 KiB. expected_revision fields are JSON preconditions; these handlers do not use If-Match. expected_revision is the entitlement security_revision returned by the libraries projection. On conflict, current_revision contains the organization policy revision; reload the libraries projection for the entitlement revision.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `folder_id` | path | integer (int64) | yes |  |

Request body (required, `application/json`): [`BloemRevisionRequest`](#bloemrevisionrequest).

| Status | Body | Meaning |
| --- | --- | --- |
| 204 |  | No Content |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: invalid JSON, unknown fields, trailing JSON or an administrative body exceeding 32 KiB. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: folder_id is not a positive integer, or the library entitlement is absent or hidden from the organization. |
| 409 | [`BloemNativeRevisionConflict`](#bloemnativerevisionconflict) | authorization_state_changed: expected_revision is not the entitlement's security_revision; current_revision carries the organization policy revision. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed: expected_revision is not positive. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `GET /api/bloem/v2/admin/organization/groups/`

List access groups in the selected organization.

Operation ID: `listBloemOrganizationGroups`.
Credentials: `bloemOrganizationContext`.

Requires the selected organization administrative context. Current account, login session, membership and policy/security revisions are revalidated; resource IDs cannot expand organization scope.

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemOrganizationGroupsResponse`](#bloemorganizationgroupsresponse) | OK |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `POST /api/bloem/v2/admin/organization/groups/`

Create an organization access group.

Operation ID: `createBloemOrganizationGroup`.
Credentials: `bloemOrganizationContext`.

Requires the selected organization administrative context. Current account, login session, membership and policy/security revisions are revalidated; resource IDs cannot expand organization scope. JSON decoding rejects unknown fields, trailing JSON and bodies exceeding 32 KiB. expected_revision fields are JSON preconditions; these handlers do not use If-Match.

Request body (required, `application/json`): [`BloemOrganizationGroupWrite`](#bloemorganizationgroupwrite).

| Status | Body | Meaning |
| --- | --- | --- |
| 201 | [`BloemOrganizationGroupMutationResponse`](#bloemorganizationgroupmutationresponse) | Created |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: invalid JSON, unknown fields, trailing JSON or a body exceeding 32 KiB. bad_request: an invalid name, quality, library ID, permission or stream/transcode cap. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 409 | [`BloemNativeRevisionConflict`](#bloemnativerevisionconflict) | authorization_state_changed: expected_revision is not the organization's policy_revision; current_revision carries the current value. conflict: the group name already exists, or is_default would replace a default group managed by entitlement policy. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed: expected_revision is not positive. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `GET /api/bloem/v2/admin/organization/groups/{id}`

Read one organization access group.

Operation ID: `getBloemOrganizationGroup`.
Credentials: `bloemOrganizationContext`.

Requires the selected organization administrative context. Current account, login session, membership and policy/security revisions are revalidated; resource IDs cannot expand organization scope.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | integer (int64) | yes |  |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemOrganizationGroupResponse`](#bloemorganizationgroupresponse) | OK |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: the group ID is not a positive integer or the group is absent from the organization. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `PUT /api/bloem/v2/admin/organization/groups/{id}`

Update an organization access group.

Operation ID: `updateBloemOrganizationGroup`.
Credentials: `bloemOrganizationContext`.

Requires the selected organization administrative context. Current account, login session, membership and policy/security revisions are revalidated; resource IDs cannot expand organization scope. JSON decoding rejects unknown fields, trailing JSON and bodies exceeding 32 KiB. expected_revision fields are JSON preconditions; these handlers do not use If-Match.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | integer (int64) | yes |  |

Request body (required, `application/json`): [`BloemOrganizationGroupWrite`](#bloemorganizationgroupwrite).

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemOrganizationGroupMutationResponse`](#bloemorganizationgroupmutationresponse) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: invalid JSON, unknown fields, trailing JSON or a body exceeding 32 KiB. bad_request: an invalid name, quality, library ID, permission or stream/transcode cap. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: the group ID is not a positive integer or the group is absent from the organization. |
| 409 | [`BloemNativeRevisionConflict`](#bloemnativerevisionconflict) | authorization_state_changed: expected_revision is not the organization's policy_revision; current_revision carries the current value. conflict: the group name already exists, is_default=false was sent for the current default group, or the group, or a default group it would replace, is managed by entitlement policy. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed: expected_revision is not positive. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `DELETE /api/bloem/v2/admin/organization/groups/{id}`

Delete an organization access group and report its impact.

Operation ID: `deleteBloemOrganizationGroup`.
Credentials: `bloemOrganizationContext`.

Requires the selected organization administrative context. Current account, login session, membership and policy/security revisions are revalidated; resource IDs cannot expand organization scope. JSON decoding rejects unknown fields, trailing JSON and bodies exceeding 32 KiB. expected_revision fields are JSON preconditions; these handlers do not use If-Match.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | integer (int64) | yes |  |

Request body (required, `application/json`): [`BloemRevisionRequest`](#bloemrevisionrequest).

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`GroupDeletionImpact`](#groupdeletionimpact) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: invalid JSON, unknown fields, trailing JSON or an administrative body exceeding 32 KiB. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: the group ID is not a positive integer or the group is absent from the organization. |
| 409 | [`BloemNativeRevisionConflict`](#bloemnativerevisionconflict) | authorization_state_changed: expected_revision is not the organization's policy_revision; current_revision carries the current value. conflict: the group is the default group, no replacement default group exists, or the group is managed by entitlement policy. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed: expected_revision is not positive. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `GET /api/bloem/v2/admin/organization/invitations`

List invitation metadata without claim tokens.

Operation ID: `listBloemOrganizationInvitations`.
Credentials: `bloemOrganizationContext`.

Requires the selected organization administrative context. Current account, login session, membership and policy/security revisions are revalidated; resource IDs cannot expand organization scope. Invitations are ordered newest first.

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemOrganizationInvitationsResponse`](#bloemorganizationinvitationsresponse) | OK |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `POST /api/bloem/v2/admin/organization/invitations`

Create a user invitation and disclose its claim token once.

Operation ID: `createBloemOrganizationInvitation`.
Credentials: `bloemOrganizationContext`.

Requires the selected organization administrative context. Current account, login session, membership and policy/security revisions are revalidated; resource IDs cannot expand organization scope. JSON decoding rejects unknown fields, trailing JSON and bodies exceeding 32 KiB. expected_revision fields are JSON preconditions; these handlers do not use If-Match. Creates role=user only; default expiry is seven days. A pending invitation for the same address in this organization is revoked. Returns claim_token once; this operation does not send email or return a claim URL. Clients build the claim link with the token in the address fragment (/invite#<claim_token>) so it never reaches a server log. delivery=link creates an invitation with an empty email and delivery link, which the invitee completes with their address; it supersedes no other invitation. Every invitation this route creates records delivery link. Do not automatically retry creation.

Request body (required, `application/json`): [`BloemOrganizationInvitationCreate`](#bloemorganizationinvitationcreate).

| Status | Body | Meaning |
| --- | --- | --- |
| 201 | [`BloemOrganizationInvitationResendResponse`](#bloemorganizationinvitationresendresponse) | Created |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: invalid JSON, unknown fields, trailing JSON or an administrative body exceeding 32 KiB. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 409 | [`BloemNativeRevisionConflict`](#bloemnativerevisionconflict) | authorization_state_changed: expected_revision is not the organization's policy_revision; current_revision carries the current value. email_taken: the email already belongs to an account. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed: expected_revision is not positive, delivery is neither link nor omitted, email is given with delivery=link or is not a bare email address otherwise, access_group_id is not one of this organization's groups, or library_ids lists a library the organization neither owns nor is entitled to. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `DELETE /api/bloem/v2/admin/organization/invitations/{id}`

Revoke an unaccepted, unrevoked user invitation in the selected organization.

Operation ID: `revokeBloemOrganizationInvitation`.
Credentials: `bloemOrganizationContext`.

Requires an organization-scoped administrative-context token matching the resolved account, organization and membership. The originating session, current authority and policy/security revisions are revalidated on each request. No organization path or header can broaden this scope. A JSON body containing expected_revision is required, including on DELETE. It must match the resolved organization's policy revision. Only role=user invitations that have not been accepted or revoked can be revoked here. Ineligible or already revoked invitations return 404. Success has no response body.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | integer (int64) | yes | Invitation in the selected organization. Invalid, missing or hidden IDs return 404. |

Request body (required, `application/json`): [`BloemOrganizationInvitationRevision`](#bloemorganizationinvitationrevision).

| Status | Body | Meaning |
| --- | --- | --- |
| 204 |  | No Content |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: invalid JSON, unknown fields, trailing JSON or an administrative body exceeding 32 KiB. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: the invitation ID is not a positive integer, or the invitation is absent, hidden by organization scope, accepted, already revoked or not role=user. |
| 409 | [`BloemNativeRevisionConflict`](#bloemnativerevisionconflict) | authorization_state_changed: expected_revision is not the organization's policy_revision; current_revision carries the current value. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed: expected_revision is not positive. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `POST /api/bloem/v2/admin/organization/invitations/{id}/resend`

Rotate an unaccepted, unrevoked user invitation and return its new claim token once.

Operation ID: `resendBloemOrganizationInvitation`.
Credentials: `bloemOrganizationContext`.

Requires an organization-scoped administrative-context token matching the resolved account, organization and membership. The originating session, current authority and policy/security revisions are revalidated on each request. No organization path or header can broaden this scope. A JSON body containing expected_revision is required, including on DELETE. It must match the resolved organization's policy revision. Only role=user invitations that have not been accepted or revoked can be renewed; expired invitations remain eligible. Rotation invalidates the previous token and renews expiry for seven days. A link invitation (empty email) stays a link invitation, and the replacement records delivery link. This endpoint returns claim_token, not claim_url or email_sent, and does not send email. The token is disclosed once and only its hash is stored. Do not automatically retry: a second successful call rotates the link again.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | integer (int64) | yes | Invitation in the selected organization. Invalid, missing or hidden IDs return 404. |

Request body (required, `application/json`): [`BloemOrganizationInvitationRevision`](#bloemorganizationinvitationrevision).

| Status | Body | Meaning |
| --- | --- | --- |
| 201 | [`BloemOrganizationInvitationResendResponse`](#bloemorganizationinvitationresendresponse) | Created |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: invalid JSON, unknown fields, trailing JSON or an administrative body exceeding 32 KiB. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: the invitation ID is not a positive integer, or the invitation is absent or hidden by organization scope. |
| 409 | [`BloemNativeRevisionConflict`](#bloemnativerevisionconflict) | authorization_state_changed: expected_revision is not the organization's policy_revision; current_revision carries the current value. invitation_not_claimable: only unaccepted, unrevoked user invitations can be renewed; reload before trying again. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed: expected_revision is not positive. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. Also returned when the invitation's email now belongs to an account. |

### `GET /api/bloem/v2/admin/organization/libraries`

List the organization library entitlement projection.

Operation ID: `listBloemOrganizationLibraries`.
Credentials: `bloemOrganizationContext`.

Requires the selected organization administrative context. Current account, login session, membership and policy/security revisions are revalidated; resource IDs cannot expand organization scope.

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemOrganizationLibrariesResponse`](#bloemorganizationlibrariesresponse) | OK |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `POST /api/bloem/v2/admin/organization/live/ticket`

Mint a single-use ticket for the organization live socket.

Operation ID: `createBloemOrganizationLiveTicket`.
Credentials: `bloemOrganizationContext`.

Organization-scoped administrative context, as for the organization's other routes. A platform-scoped context is refused (403 insufficient_organization_authority). A context opened under break-glass support access is accepted. The context is revalidated on every request here and, for the life of the socket, every 15 seconds. The ticket binds the socket to the one organization the context names and carries the context's claims, never the context itself. It is single use and valid for 30 seconds; fetch a new one for every connection. The route takes no body (an empty body, {} or null). Mint at most 30 a minute per account. The response is Cache-Control: no-store. Advertised publicly by organization_live_v1 in feature_tokens.

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`OrgLiveTicket`](#orgliveticket) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: the route takes no body. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 429 | [`BloemNativeError`](README.md#bloemnativeerror) | rate_limited: more than 30 tickets a minute for the account on this server (Retry-After: seconds). |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization is unavailable. live_unavailable (Retry-After: 5): the server's change feed is down. Back off; after 3 failed attempts in a row fall back to polling. |

### `GET /api/bloem/v2/admin/organization/overview`

Read the selected organization overview.

Operation ID: `getBloemOrganizationOverview`.
Credentials: `bloemOrganizationContext`.

Requires the selected organization administrative context. Current account, login session, membership and policy/security revisions are revalidated; resource IDs cannot expand organization scope.

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemOrganizationSummaryResponse`](#bloemorganizationsummaryresponse) | OK |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: the selected organization no longer exists. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `GET /api/bloem/v2/admin/organization/people/`

Page organization people and their profiles.

Operation ID: `listBloemOrganizationPeople`.
Credentials: `bloemOrganizationContext`.

Requires the selected organization administrative context. Current account, login session, membership and policy/security revisions are revalidated; resource IDs cannot expand organization scope.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `query` | query | string |  | Case-insensitive substring of the account email, username or a profile name. |
| `status` | query | string |  | Membership status filter: invited, active or suspended. Repeat the parameter or separate values with commas. |
| `group_id` | query | string |  | Access group filter of positive IDs. Repeat the parameter or separate values with commas. |
| `active_since` | query | string |  | RFC3339 timestamp; matches people whose membership or a profile changed at or after it. |
| `sort` | query | string: `name`, `email`, `recent_activity` |  | name (default), email or recent_activity. |
| `cursor` | query | string |  | Opaque next_cursor from the previous page. |
| `limit` | query | integer |  | Page size from 1 to 200; defaults to 50. |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`Page`](#page) | OK |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed: limit, group_id or active_since is malformed, a status or sort value is unknown, or cursor is invalid. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `POST /api/bloem/v2/admin/organization/people/bulk-jobs`

Enqueue a people bulk mutation.

Operation ID: `createBloemOrganizationPeopleBulkJob`.
Credentials: `bloemOrganizationContext`.

Requires the selected organization administrative context. Current account, login session, membership and policy/security revisions are revalidated; resource IDs cannot expand organization scope. JSON decoding rejects unknown fields, trailing JSON and bodies exceeding 32 KiB. expected_revision fields are JSON preconditions; these handlers do not use If-Match. kind is assign_group (with a positive group_id), suspend_memberships or reactivate_memberships (without group_id). Repeating the same kind and group for a selection returns the existing job.

Request body (required, `application/json`): [`BulkAction`](#bulkaction).

| Status | Body | Meaning |
| --- | --- | --- |
| 201 | [`BloemPeopleJobResponse`](#bloempeoplejobresponse) | Created |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: invalid JSON, unknown fields, trailing JSON or an administrative body exceeding 32 KiB. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: the selection token is invalid or belongs to another organization. group_id may also not be a group in the organization. |
| 409 | [`BloemNativeRevisionConflict`](#bloemnativerevisionconflict) | selection_expired: create a new selection; authorization_state_changed: the actor's authority changed since the selection. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed (fields.request): kind or group_id is invalid for the action, or selection_token is missing. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `GET /api/bloem/v2/admin/organization/people/bulk-jobs/{job_id}`

Read progress and per-record results of a people job.

Operation ID: `getBloemOrganizationPeopleBulkJob`.
Credentials: `bloemOrganizationContext`.

Requires the selected organization administrative context. Current account, login session, membership and policy/security revisions are revalidated; resource IDs cannot expand organization scope.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `job_id` | path | string | yes |  |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemPeopleJobResponse`](#bloempeoplejobresponse) | OK |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: the job is absent from the organization. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `POST /api/bloem/v2/admin/organization/people/policy-jobs`

Enqueue a confirmed people policy command.

Operation ID: `createBloemOrganizationPeoplePolicyJob`.
Credentials: `bloemOrganizationContext`.

Requires the selected organization administrative context. Current account, login session, membership and policy/security revisions are revalidated; resource IDs cannot expand organization scope. JSON decoding rejects unknown fields, trailing JSON and bodies exceeding 32 KiB. expected_revision fields are JSON preconditions; these handlers do not use If-Match. An idempotency_key of 1 to 128 characters is required, in the body or the Idempotency-Key header. Repeating the command with the same key returns the original job; the same key with a different command returns 409 idempotency_conflict. A header key that differs from the body's returns 409 idempotency_key_conflict.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `Idempotency-Key` | header | string |  | The command's idempotency_key, sent as a header. When the body also carries idempotency_key, the two must match. |

Request body (required, `application/json`): [`BloemPolicyBulkAction`](#bloempolicybulkaction).

| Status | Body | Meaning |
| --- | --- | --- |
| 201 | [`BloemPeopleJobResponse`](#bloempeoplejobresponse) | Created |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: invalid JSON, unknown fields, trailing JSON or an administrative body exceeding 32 KiB. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: the selection token is invalid or belongs to another organization. The command's template or cohort may also not exist. |
| 409 | [`BloemNativeRevisionConflict`](#bloemnativerevisionconflict) | idempotency_conflict: the idempotency_key was already used for a different command; policy_confirmation_stale: the preview changed or expired; selection_expired: the selection expired; authorization_state_changed: authorization changed since the preview. idempotency_key_conflict: the Idempotency-Key header differs from the body's idempotency_key. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed: idempotency_key is missing or longer than 128 characters, selection_token or confirmation_token is missing, or the command is invalid. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `GET /api/bloem/v2/admin/organization/people/policy-jobs/{job_id}`

Read progress and per-record results of a people job.

Operation ID: `getBloemOrganizationPeoplePolicyJob`.
Credentials: `bloemOrganizationContext`.

Requires the selected organization administrative context. Current account, login session, membership and policy/security revisions are revalidated; resource IDs cannot expand organization scope.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `job_id` | path | string | yes |  |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemPeopleJobResponse`](#bloempeoplejobresponse) | OK |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: the job is absent from the organization or is not a policy job. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `POST /api/bloem/v2/admin/organization/people/policy-jobs/{job_id}/cancel`

Cancel an eligible people policy job.

Operation ID: `cancelBloemOrganizationPeoplePolicyJob`.
Credentials: `bloemOrganizationContext`.

Requires the selected organization administrative context. Current account, login session, membership and policy/security revisions are revalidated; resource IDs cannot expand organization scope. No request body is read. A completed, failed or cancelled job is returned unchanged.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `job_id` | path | string | yes |  |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemPeopleJobResponse`](#bloempeoplejobresponse) | OK |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: the job is absent from the organization. |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | job_not_cancellable: the job is not a policy job; authorization_state_changed: the actor's authority changed since the job was queued. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `POST /api/bloem/v2/admin/organization/people/policy-previews`

Preview a policy command and obtain a bound confirmation token.

Operation ID: `previewBloemOrganizationPeoplePolicy`.
Credentials: `bloemOrganizationContext`.

Requires the selected organization administrative context. Current account, login session, membership and policy/security revisions are revalidated; resource IDs cannot expand organization scope. JSON decoding rejects unknown fields, trailing JSON and bodies exceeding 32 KiB. expected_revision fields are JSON preconditions; these handlers do not use If-Match.

Request body (required, `application/json`): [`BloemPeoplePreviewRequest`](#bloempeoplepreviewrequest).

| Status | Body | Meaning |
| --- | --- | --- |
| 201 | [`BloemPeoplePreviewResponse`](#bloempeoplepreviewresponse) | Created |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: invalid JSON, unknown fields, trailing JSON or an administrative body exceeding 32 KiB. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: the selection token is invalid or belongs to another organization. The command's template or cohort may also not exist. |
| 409 | [`BloemNativeRevisionConflict`](#bloemnativerevisionconflict) | selection_expired: create a new selection; authorization_state_changed: the actor's authority changed since the selection. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed (fields.request): the policy command is invalid. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `POST /api/bloem/v2/admin/organization/people/selections`

Create an immutable expiring selection from people filters.

Operation ID: `createBloemOrganizationPeopleSelection`.
Credentials: `bloemOrganizationContext`.

Requires the selected organization administrative context. Current account, login session, membership and policy/security revisions are revalidated; resource IDs cannot expand organization scope. JSON decoding rejects unknown fields, trailing JSON and bodies exceeding 32 KiB. expected_revision fields are JSON preconditions; these handlers do not use If-Match. Selections expire after 15 minutes.

Request body (required, `application/json`): [`BloemPeopleSelectionRequest`](#bloempeopleselectionrequest).

| Status | Body | Meaning |
| --- | --- | --- |
| 201 | [`BloemPeopleSelectionResponse`](#bloempeopleselectionresponse) | Created |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: invalid JSON, unknown fields, trailing JSON or an administrative body exceeding 32 KiB. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed (fields.filters): a status or sort value is unknown, or a group ID is not positive. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `GET /api/bloem/v2/admin/organization/people/{account_id}/`

Read an organization person and profile summary.

Operation ID: `getBloemOrganizationPerson`.
Credentials: `bloemOrganizationContext`.

Requires the selected organization administrative context. Current account, login session, membership and policy/security revisions are revalidated; resource IDs cannot expand organization scope.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `account_id` | path | integer (int64) | yes |  |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemPersonResponse`](#bloempersonresponse) | OK |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: account_id is not a positive integer or the account is not a member of the organization. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `GET /api/bloem/v2/admin/organization/people/{account_id}/devices`

List the devices a member's profiles have used.

Operation ID: `listBloemOrganizationPersonDevices`.
Credentials: `bloemOrganizationContext`.

Requires the selected organization administrative context. Current account, login session, membership and policy/security revisions are revalidated; resource IDs cannot expand organization scope. Who may act on whom is judged under row locks in the same transaction as the write: an organization administrator acts on ordinary members only; the organization owner may also act on the organization's other administrators; nobody acts on themselves; only a platform administrator acts on the organization owner; a platform-level account is touched only where the server Owner rule allows. A refusal is 409 target_protected with a reason, never 403. Ids outside the organization are indistinguishable from ids that do not exist (404). Every call writes its own audit event, and the support rate limits count refused calls too.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `account_id` | path | integer (int64) | yes |  |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemSupportDevicesResponse`](#bloemsupportdevicesresponse) | OK |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: account_id is not a positive integer or not a member of the organization; the session, device, profile or group is not this person's or this organization's. |
| 409 | [`BloemSupportConflict`](#bloemsupportconflict) | target_protected (reason self, platform_account, organization_owner or organization_admin): the person is protected from this actor. membership_not_active: the membership is invited or suspended. account_shared: the account belongs to more than one organization, so an account-wide effect is refused. authorization_state_changed: the stale revision; current_revision carries the current value. |
| 429 | [`BloemNativeError`](README.md#bloemnativeerror) | rate_limited: a support rate limit is spent; Retry-After says when the oldest counted action leaves its window. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `DELETE /api/bloem/v2/admin/organization/people/{account_id}/devices/{device_id}`

Sign a member out of one device.

Operation ID: `signOutBloemOrganizationPersonDevice`.
Credentials: `bloemOrganizationContext`.

Requires the selected organization administrative context. Current account, login session, membership and policy/security revisions are revalidated; resource IDs cannot expand organization scope. Who may act on whom is judged under row locks in the same transaction as the write: an organization administrator acts on ordinary members only; the organization owner may also act on the organization's other administrators; nobody acts on themselves; only a platform administrator acts on the organization owner; a platform-level account is touched only where the server Owner rule allows. A refusal is 409 target_protected with a reason, never 403. Ids outside the organization are indistinguishable from ids that do not exist (404). Every call writes its own audit event, and the support rate limits count refused calls too. Ends the person's sessions opened from the device and forgets its registration and per-device settings for their profiles in this organization. Does not raise the security revision and does not stop a stream that is playing. A device the person does not have is 404.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `account_id` | path | integer (int64) | yes |  |
| `device_id` | path | string | yes |  |

| Status | Body | Meaning |
| --- | --- | --- |
| 204 |  | No Content |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: account_id is not a positive integer or not a member of the organization; the session, device, profile or group is not this person's or this organization's. |
| 409 | [`BloemSupportConflict`](#bloemsupportconflict) | target_protected (reason self, platform_account, organization_owner or organization_admin): the person is protected from this actor. membership_not_active: the membership is invited or suspended. account_shared: the account belongs to more than one organization, so an account-wide effect is refused. authorization_state_changed: the stale revision; current_revision carries the current value. |
| 429 | [`BloemNativeError`](README.md#bloemnativeerror) | rate_limited: a support rate limit is spent; Retry-After says when the oldest counted action leaves its window. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `PATCH /api/bloem/v2/admin/organization/people/{account_id}/memberships/current`

Change an organization person membership status.

Operation ID: `updateBloemOrganizationPersonMembership`.
Credentials: `bloemOrganizationContext`.

Requires the selected organization administrative context. Current account, login session, membership and policy/security revisions are revalidated; resource IDs cannot expand organization scope. JSON decoding rejects unknown fields, trailing JSON and bodies exceeding 32 KiB. expected_revision fields are JSON preconditions; these handlers do not use If-Match.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `account_id` | path | integer (int64) | yes |  |

Request body (required, `application/json`): [`BloemPeopleMembershipUpdate`](#bloempeoplemembershipupdate).

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemPersonResponse`](#bloempersonresponse) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: invalid JSON, unknown fields, trailing JSON or an administrative body exceeding 32 KiB. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: account_id is not a positive integer or the account is not a member of the organization. |
| 409 | [`BloemNativeRevisionConflict`](#bloemnativerevisionconflict) | authorization_state_changed: expected_revision is not the person's security_revision; current_revision carries the current value. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed (fields.request): expected_revision is not positive, status is not active or suspended, or the organization owner would be suspended. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `POST /api/bloem/v2/admin/organization/people/{account_id}/password-reset`

Issue a single-use password reset link for a member.

Operation ID: `createBloemOrganizationPersonPasswordReset`.
Credentials: `bloemOrganizationContext`.

Requires the selected organization administrative context. Current account, login session, membership and policy/security revisions are revalidated; resource IDs cannot expand organization scope. Who may act on whom is judged under row locks in the same transaction as the write: an organization administrator acts on ordinary members only; the organization owner may also act on the organization's other administrators; nobody acts on themselves; only a platform administrator acts on the organization owner; a platform-level account is touched only where the server Owner rule allows. A refusal is 409 target_protected with a reason, never 403. Ids outside the organization are indistinguishable from ids that do not exist (404). Every call writes its own audit event, and the support rate limits count refused calls too. The administrator never types or sees a password. The link is Silo's reset link (one live link per account; issuing replaces it) and is completed on Silo's public reset route, which sets the password, clears the temporary flag and signs the person out everywhere. The response is Cache-Control: no-store. With delivery=link the person also receives an email notice, without the link. The server refuses before replacing a live link when the account cannot take the delivery.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `account_id` | path | integer (int64) | yes |  |

Request body (required, `application/json`): [`BloemSupportResetRequest`](#bloemsupportresetrequest).

| Status | Body | Meaning |
| --- | --- | --- |
| 201 | [`BloemSupportResetResponse`](#bloemsupportresetresponse) | Created |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: invalid JSON, unknown fields, trailing JSON or an administrative body exceeding 32 KiB. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: account_id is not a positive integer or not a member of the organization; the session, device, profile or group is not this person's or this organization's. |
| 409 | [`BloemSupportConflict`](#bloemsupportconflict) | target_protected (reason self, platform_account, organization_owner or organization_admin): the person is protected from this actor. membership_not_active: the membership is invited or suspended. account_shared: the account belongs to more than one organization, so an account-wide effect is refused. authorization_state_changed: the stale revision; current_revision carries the current value. password_login_disabled: the account signs in through an external provider. account_disabled: the account is disabled. email_unavailable: delivery=email and the account has no valid address. capability_not_configured (capability email or link): no mail server or no public URL. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed: expected_revision is not positive or delivery is not email or link. |
| 429 | [`BloemNativeError`](README.md#bloemnativeerror) | rate_limited: a support rate limit is spent; Retry-After says when the oldest counted action leaves its window. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `POST /api/bloem/v2/admin/organization/people/{account_id}/profiles`

Add a profile to a member.

Operation ID: `createBloemOrganizationPersonProfile`.
Credentials: `bloemOrganizationContext`.

Requires the selected organization administrative context. Current account, login session, membership and policy/security revisions are revalidated; resource IDs cannot expand organization scope. Who may act on whom is judged under row locks in the same transaction as the write: an organization administrator acts on ordinary members only; the organization owner may also act on the organization's other administrators; nobody acts on themselves; only a platform administrator acts on the organization owner; a platform-level account is touched only where the server Owner rule allows. A refusal is 409 target_protected with a reason, never 403. Ids outside the organization are indistinguishable from ids that do not exist (404). Every call writes its own audit event, and the support rate limits count refused calls too. The account's profile limit applies. The administrator cannot set a PIN or parental fields.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `account_id` | path | integer (int64) | yes |  |

Request body (required, `application/json`): [`BloemSupportProfileCreate`](#bloemsupportprofilecreate).

| Status | Body | Meaning |
| --- | --- | --- |
| 201 | [`BloemSupportProfileResponse`](#bloemsupportprofileresponse) | Created |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: invalid JSON, unknown fields, trailing JSON or an administrative body exceeding 32 KiB. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: account_id is not a positive integer or not a member of the organization; the session, device, profile or group is not this person's or this organization's. |
| 409 | [`BloemSupportConflict`](#bloemsupportconflict) | target_protected (reason self, platform_account, organization_owner or organization_admin): the person is protected from this actor. membership_not_active: the membership is invited or suspended. account_shared: the account belongs to more than one organization, so an account-wide effect is refused. authorization_state_changed: the stale revision; current_revision carries the current value. name_conflict: the account already has a profile with this name. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed: name is empty, too long or has control characters, or group_id is not a group of this organization. profile_limit_reached: the account is at its profile limit. |
| 429 | [`BloemNativeError`](README.md#bloemnativeerror) | rate_limited: a support rate limit is spent; Retry-After says when the oldest counted action leaves its window. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `PATCH /api/bloem/v2/admin/organization/people/{account_id}/profiles/{profile_id}`

Assign an organization person profile to an access group.

Operation ID: `updateBloemOrganizationPersonProfile`.
Credentials: `bloemOrganizationContext`.

Requires the selected organization administrative context. Current account, login session, membership and policy/security revisions are revalidated; resource IDs cannot expand organization scope. JSON decoding rejects unknown fields, trailing JSON and bodies exceeding 32 KiB. expected_revision fields are JSON preconditions; these handlers do not use If-Match.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `account_id` | path | integer (int64) | yes |  |
| `profile_id` | path | string | yes |  |

Request body (required, `application/json`): [`BloemPeopleProfileUpdate`](#bloempeopleprofileupdate).

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemPersonResponse`](#bloempersonresponse) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: invalid JSON, unknown fields, trailing JSON or an administrative body exceeding 32 KiB. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: account_id is not a positive integer or the account is not a member of the organization. The profile or group_id may also be absent from the organization. |
| 409 | [`BloemNativeRevisionConflict`](#bloemnativerevisionconflict) | authorization_state_changed: expected_revision is not the person's security_revision; current_revision carries the current value. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed (fields.request): expected_revision or group_id is not positive. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `DELETE /api/bloem/v2/admin/organization/people/{account_id}/profiles/{profile_id}`

Remove a member's profile.

Operation ID: `removeBloemOrganizationPersonProfile`.
Credentials: `bloemOrganizationContext`.

Requires the selected organization administrative context. Current account, login session, membership and policy/security revisions are revalidated; resource IDs cannot expand organization scope. Who may act on whom is judged under row locks in the same transaction as the write: an organization administrator acts on ordinary members only; the organization owner may also act on the organization's other administrators; nobody acts on themselves; only a platform administrator acts on the organization owner; a platform-level account is touched only where the server Owner rule allows. A refusal is 409 target_protected with a reason, never 403. Ids outside the organization are indistinguishable from ids that do not exist (404). Every call writes its own audit event, and the support rate limits count refused calls too. Removes the profile's watch history and personal collections; this cannot be undone. The primary profile cannot be removed. Sessions bound to the profile end.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `account_id` | path | integer (int64) | yes |  |
| `profile_id` | path | string | yes |  |

Request body (required, `application/json`): [`BloemSupportProfileRevision`](#bloemsupportprofilerevision).

| Status | Body | Meaning |
| --- | --- | --- |
| 204 |  | No Content |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: invalid JSON, unknown fields, trailing JSON or an administrative body exceeding 32 KiB. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: account_id is not a positive integer or not a member of the organization; the session, device, profile or group is not this person's or this organization's. |
| 409 | [`BloemSupportConflict`](#bloemsupportconflict) | target_protected (reason self, platform_account, organization_owner or organization_admin): the person is protected from this actor. membership_not_active: the membership is invited or suspended. account_shared: the account belongs to more than one organization, so an account-wide effect is refused. authorization_state_changed: the stale revision; current_revision carries the current value. primary_profile_protected: the primary profile cannot be removed. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed: expected_revision is not positive. |
| 429 | [`BloemNativeError`](README.md#bloemnativeerror) | rate_limited: a support rate limit is spent; Retry-After says when the oldest counted action leaves its window. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `PATCH /api/bloem/v2/admin/organization/people/{account_id}/profiles/{profile_id}/details`

Rename a member's profile.

Operation ID: `renameBloemOrganizationPersonProfile`.
Credentials: `bloemOrganizationContext`.

Requires the selected organization administrative context. Current account, login session, membership and policy/security revisions are revalidated; resource IDs cannot expand organization scope. Who may act on whom is judged under row locks in the same transaction as the write: an organization administrator acts on ordinary members only; the organization owner may also act on the organization's other administrators; nobody acts on themselves; only a platform administrator acts on the organization owner; a platform-level account is touched only where the server Owner rule allows. A refusal is 409 target_protected with a reason, never 403. Ids outside the organization are indistinguishable from ids that do not exist (404). Every call writes its own audit event, and the support rate limits count refused calls too. Uses the profile's own revision and does not sign the person out.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `account_id` | path | integer (int64) | yes |  |
| `profile_id` | path | string | yes |  |

Request body (required, `application/json`): [`BloemSupportProfileRename`](#bloemsupportprofilerename).

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemSupportProfileResponse`](#bloemsupportprofileresponse) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: invalid JSON, unknown fields, trailing JSON or an administrative body exceeding 32 KiB. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: account_id is not a positive integer or not a member of the organization; the session, device, profile or group is not this person's or this organization's. |
| 409 | [`BloemSupportConflict`](#bloemsupportconflict) | target_protected (reason self, platform_account, organization_owner or organization_admin): the person is protected from this actor. membership_not_active: the membership is invited or suspended. account_shared: the account belongs to more than one organization, so an account-wide effect is refused. authorization_state_changed: the stale revision; current_revision carries the current value. name_conflict: another profile of the account has this name. For a stale profile revision, authorization_state_changed with current_revision. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed: expected_revision is not positive or name is invalid. |
| 429 | [`BloemNativeError`](README.md#bloemnativeerror) | rate_limited: a support rate limit is spent; Retry-After says when the oldest counted action leaves its window. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `DELETE /api/bloem/v2/admin/organization/people/{account_id}/profiles/{profile_id}/pin`

Clear a member's forgotten profile PIN.

Operation ID: `clearBloemOrganizationPersonProfilePin`.
Credentials: `bloemOrganizationContext`.

Requires the selected organization administrative context. Current account, login session, membership and policy/security revisions are revalidated; resource IDs cannot expand organization scope. Who may act on whom is judged under row locks in the same transaction as the write: an organization administrator acts on ordinary members only; the organization owner may also act on the organization's other administrators; nobody acts on themselves; only a platform administrator acts on the organization owner; a platform-level account is touched only where the server Owner rule allows. A refusal is 409 target_protected with a reason, never 403. Ids outside the organization are indistinguishable from ids that do not exist (404). Every call writes its own audit event, and the support rate limits count refused calls too. The administrator never sets a PIN: the member or the household's main profile chooses a new one. Clearing the primary profile's PIN is allowed and audited. Clearing a profile that has no PIN succeeds. A profile locked by wrong guesses works at once.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `account_id` | path | integer (int64) | yes |  |
| `profile_id` | path | string | yes |  |

Request body (required, `application/json`): [`BloemSupportProfileRevision`](#bloemsupportprofilerevision).

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemSupportProfileOnlyResponse`](#bloemsupportprofileonlyresponse) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: invalid JSON, unknown fields, trailing JSON or an administrative body exceeding 32 KiB. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: account_id is not a positive integer or not a member of the organization; the session, device, profile or group is not this person's or this organization's. |
| 409 | [`BloemSupportConflict`](#bloemsupportconflict) | target_protected (reason self, platform_account, organization_owner or organization_admin): the person is protected from this actor. membership_not_active: the membership is invited or suspended. account_shared: the account belongs to more than one organization, so an account-wide effect is refused. authorization_state_changed: the stale revision; current_revision carries the current value. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed: expected_revision is not positive. |
| 429 | [`BloemNativeError`](README.md#bloemnativeerror) | rate_limited: a support rate limit is spent; Retry-After says when the oldest counted action leaves its window. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `GET /api/bloem/v2/admin/organization/people/{account_id}/sessions`

List a member's live sessions.

Operation ID: `listBloemOrganizationPersonSessions`.
Credentials: `bloemOrganizationContext`.

Requires the selected organization administrative context. Current account, login session, membership and policy/security revisions are revalidated; resource IDs cannot expand organization scope. Who may act on whom is judged under row locks in the same transaction as the write: an organization administrator acts on ordinary members only; the organization owner may also act on the organization's other administrators; nobody acts on themselves; only a platform administrator acts on the organization owner; a platform-level account is touched only where the server Owner rule allows. A refusal is 409 target_protected with a reason, never 403. Ids outside the organization are indistinguishable from ids that do not exist (404). Every call writes its own audit event, and the support rate limits count refused calls too.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `account_id` | path | integer (int64) | yes |  |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemSupportSessionsResponse`](#bloemsupportsessionsresponse) | OK |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: account_id is not a positive integer or not a member of the organization; the session, device, profile or group is not this person's or this organization's. |
| 409 | [`BloemSupportConflict`](#bloemsupportconflict) | target_protected (reason self, platform_account, organization_owner or organization_admin): the person is protected from this actor. membership_not_active: the membership is invited or suspended. account_shared: the account belongs to more than one organization, so an account-wide effect is refused. authorization_state_changed: the stale revision; current_revision carries the current value. |
| 429 | [`BloemNativeError`](README.md#bloemnativeerror) | rate_limited: a support rate limit is spent; Retry-After says when the oldest counted action leaves its window. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `DELETE /api/bloem/v2/admin/organization/people/{account_id}/sessions`

Sign a member out everywhere.

Operation ID: `revokeBloemOrganizationPersonSessions`.
Credentials: `bloemOrganizationContext`.

Requires the selected organization administrative context. Current account, login session, membership and policy/security revisions are revalidated; resource IDs cannot expand organization scope. Who may act on whom is judged under row locks in the same transaction as the write: an organization administrator acts on ordinary members only; the organization owner may also act on the organization's other administrators; nobody acts on themselves; only a platform administrator acts on the organization owner; a platform-level account is touched only where the server Owner rule allows. A refusal is 409 target_protected with a reason, never 403. Ids outside the organization are indistinguishable from ids that do not exist (404). Every call writes its own audit event, and the support rate limits count refused calls too. Raises the person's security_revision, which ends membership-bound tokens and older account-login sessions,, withdraws the device sign-ins the account approved that no device has collected, and revokes every session of the account, impersonation sessions included. The person's personal API keys survive.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `account_id` | path | integer (int64) | yes |  |

Request body (required, `application/json`): [`BloemSupportProfileRevision`](#bloemsupportprofilerevision).

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemSupportSignOutResponse`](#bloemsupportsignoutresponse) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: invalid JSON, unknown fields, trailing JSON or an administrative body exceeding 32 KiB. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: account_id is not a positive integer or not a member of the organization; the session, device, profile or group is not this person's or this organization's. |
| 409 | [`BloemSupportConflict`](#bloemsupportconflict) | target_protected (reason self, platform_account, organization_owner or organization_admin): the person is protected from this actor. membership_not_active: the membership is invited or suspended. account_shared: the account belongs to more than one organization, so an account-wide effect is refused. authorization_state_changed: the stale revision; current_revision carries the current value. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed: expected_revision is not positive. |
| 429 | [`BloemNativeError`](README.md#bloemnativeerror) | rate_limited: a support rate limit is spent; Retry-After says when the oldest counted action leaves its window. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: the store is unavailable. dependency_unavailable (Retry-After: 30): the sign-out took effect but a connected service could not be told; retrying is safe. |

### `DELETE /api/bloem/v2/admin/organization/people/{account_id}/sessions/{session_id}`

Sign a member out of one session.

Operation ID: `revokeBloemOrganizationPersonSession`.
Credentials: `bloemOrganizationContext`.

Requires the selected organization administrative context. Current account, login session, membership and policy/security revisions are revalidated; resource IDs cannot expand organization scope. Who may act on whom is judged under row locks in the same transaction as the write: an organization administrator acts on ordinary members only; the organization owner may also act on the organization's other administrators; nobody acts on themselves; only a platform administrator acts on the organization owner; a platform-level account is touched only where the server Owner rule allows. A refusal is 409 target_protected with a reason, never 403. Ids outside the organization are indistinguishable from ids that do not exist (404). Every call writes its own audit event, and the support rate limits count refused calls too. Does not raise the security revision. Succeeds when the session already ended. An impersonation session, or one that is not this person's, is 404.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `account_id` | path | integer (int64) | yes |  |
| `session_id` | path | string | yes |  |

| Status | Body | Meaning |
| --- | --- | --- |
| 204 |  | No Content |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: account_id is not a positive integer or not a member of the organization; the session, device, profile or group is not this person's or this organization's. |
| 409 | [`BloemSupportConflict`](#bloemsupportconflict) | target_protected (reason self, platform_account, organization_owner or organization_admin): the person is protected from this actor. membership_not_active: the membership is invited or suspended. account_shared: the account belongs to more than one organization, so an account-wide effect is refused. authorization_state_changed: the stale revision; current_revision carries the current value. |
| 429 | [`BloemNativeError`](README.md#bloemnativeerror) | rate_limited: a support rate limit is spent; Retry-After says when the oldest counted action leaves its window. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `GET /api/bloem/v2/admin/organization/policy-decisions`

Page sanitized organization policy decision explanations.

Operation ID: `listBloemOrganizationPolicyDecisions`.
Credentials: `bloemOrganizationContext`.

Requires the selected organization administrative context. Current account, login session, membership and policy/security revisions are revalidated; resource IDs cannot expand organization scope. Decisions are ordered newest first; next_cursor is omitted on the last page.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `decision_name` | query | string |  | Exact decision name filter. |
| `cursor` | query | string |  | Opaque next_cursor from the previous page. |
| `limit` | query | integer |  | Page size from 1 to 200; defaults to 100. |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemPolicyDecisionsResponse`](#bloempolicydecisionsresponse) | OK |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed: limit is outside 1 to 200, or cursor is malformed. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `GET /api/bloem/v2/admin/organization/policy-decisions/{id}`

Read a sanitized organization policy decision explanation.

Operation ID: `getBloemOrganizationPolicyDecision`.
Credentials: `bloemOrganizationContext`.

Requires the selected organization administrative context. Current account, login session, membership and policy/security revisions are revalidated; resource IDs cannot expand organization scope.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | integer (int64) | yes |  |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemPolicyDecisionResponse`](#bloempolicydecisionresponse) | OK |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: the decision ID is not a positive integer or the decision is absent from the organization. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `GET /api/bloem/v2/admin/organization/streams`

List the organization's live streams.

Operation ID: `listBloemOrganizationStreams`.
Credentials: `bloemOrganizationContext`.

Requires the selected organization administrative context. Current account, login session, membership and policy/security revisions are revalidated; resource IDs cannot expand organization scope. Who may act on whom is judged under row locks in the same transaction as the write: an organization administrator acts on ordinary members only; the organization owner may also act on the organization's other administrators; nobody acts on themselves; only a platform administrator acts on the organization owner; a platform-level account is touched only where the server Owner rule allows. A refusal is 409 target_protected with a reason, never 403. Ids outside the organization are indistinguishable from ids that do not exist (404). Every call writes its own audit event, and the support rate limits count refused calls too. The organization filter is applied in SQL, so cursors and pages are exact. The list is the truth: the org.streams channel of the organization live socket (createBloemOrganizationLiveTicket) only says which stream changed, and the client re-reads.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `limit` | query | integer (int64) |  | Page size from 1 to 100; defaults to 50. |
| `cursor` | query | string |  | Opaque next_cursor from the previous page. |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemSupportStreamsResponse`](#bloemsupportstreamsresponse) | OK |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed: limit is outside 1 to 100, cursor is malformed, or a parameter is not supported. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `POST /api/bloem/v2/admin/organization/streams/{session_id}/message`

Show a message on one of the organization's streams.

Operation ID: `messageBloemOrganizationStream`.
Credentials: `bloemOrganizationContext`.

Requires the selected organization administrative context. Current account, login session, membership and policy/security revisions are revalidated; resource IDs cannot expand organization scope. Who may act on whom is judged under row locks in the same transaction as the write: an organization administrator acts on ordinary members only; the organization owner may also act on the organization's other administrators; nobody acts on themselves; only a platform administrator acts on the organization owner; a platform-level account is touched only where the server Owner rule allows. A refusal is 409 target_protected with a reason, never 403. Ids outside the organization are indistinguishable from ids that do not exist (404). Every call writes its own audit event, and the support rate limits count refused calls too. Keeps Silo's client-allocated command identity (command_id and sequence), applied once per session. A replay of an applied identity answers 200 with the recorded receipt and sends nothing.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `session_id` | path | string | yes |  |

Request body (required, `application/json`): [`BloemSupportStreamMessage`](#bloemsupportstreammessage).

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemSupportStreamMessageReceipt`](#bloemsupportstreammessagereceipt) | This command identity was already applied; the recorded receipt is returned and nothing is dispatched. |
| 202 | [`BloemSupportStreamMessageReceipt`](#bloemsupportstreammessagereceipt) | Accepted |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: invalid JSON, unknown fields, trailing JSON or an administrative body exceeding 32 KiB. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such session in this organization. |
| 409 | [`BloemSupportConflict`](#bloemsupportconflict) | target_protected (reason self or platform_account). stale_sequence: the sequence is behind the session's latest applied command (X-Silo-Latest-Sequence carries it). idempotency_conflict: the command_id was applied with different content. realtime_unavailable: the player has no realtime connection. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed: command_id, sequence, title or message is invalid. |
| 429 | [`BloemNativeError`](README.md#bloemnativeerror) | rate_limited: a support rate limit is spent; Retry-After says when the oldest counted action leaves its window. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: the store or stream control is unavailable. dependency_unavailable (Retry-After: 30): the server holding the session did not answer, so the command may have been applied; retry with the same identity. |

### `POST /api/bloem/v2/admin/organization/streams/{session_id}/stop`

Stop one of the organization's streams.

Operation ID: `stopBloemOrganizationStream`.
Credentials: `bloemOrganizationContext`.

Requires the selected organization administrative context. Current account, login session, membership and policy/security revisions are revalidated; resource IDs cannot expand organization scope. Who may act on whom is judged under row locks in the same transaction as the write: an organization administrator acts on ordinary members only; the organization owner may also act on the organization's other administrators; nobody acts on themselves; only a platform administrator acts on the organization owner; a platform-level account is touched only where the server Owner rule allows. A refusal is 409 target_protected with a reason, never 403. Ids outside the organization are indistinguishable from ids that do not exist (404). Every call writes its own audit event, and the support rate limits count refused calls too. Silo's terminate semantics: the session's authority is revoked durably first, then the player is told as best effort. Safe to retry. Any person of the organization may have a stream stopped, administrators and the owner included; the actor's own stream and a platform-level account's stream are refused (409 target_protected). A session outside the organization is 404.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `session_id` | path | string | yes |  |

Request body (optional, `application/json`): [`BloemSupportStreamStop`](#bloemsupportstreamstop).

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemSupportStreamStopResponse`](#bloemsupportstreamstopresponse) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: invalid JSON, unknown fields, trailing JSON or an administrative body exceeding 32 KiB. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such session in this organization. |
| 409 | [`BloemSupportConflict`](#bloemsupportconflict) | target_protected (reason self or platform_account): the stream belongs to the actor or to a platform-level account. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed: reason is longer than 1024 characters. |
| 429 | [`BloemNativeError`](README.md#bloemnativeerror) | rate_limited: a support rate limit is spent; Retry-After says when the oldest counted action leaves its window. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: the store or stream control is unavailable. dependency_unavailable (Retry-After: 30): the server holding the session did not answer; its authority is already revoked and retrying is safe. |

### `DELETE /api/bloem/v2/admin/organization/support-access`

End the break-glass support access this pass was opened under.

Operation ID: `closeBloemOrganizationSupportAccess`.
Credentials: `bloemOrganizationContext`.

Requires the selected organization administrative context. Current account, login session, membership and policy/security revisions are revalidated; resource IDs cannot expand organization scope. Only a pass opened under support access can close one; the pass ends with it. The closing is recorded and shown to the organization's administrators in Activity.

| Status | Body | Meaning |
| --- | --- | --- |
| 204 |  | No Content |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: this pass was not opened under support access, or the access already ended. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `GET /api/bloem/v2/admin/organization/support-capabilities`

Say which support operations this server can serve.

Operation ID: `getBloemOrganizationSupportCapabilities`.
Credentials: `bloemOrganizationContext`.

Requires the selected organization administrative context. Current account, login session, membership and policy/security revisions are revalidated; resource IDs cannot expand organization scope. A client hides what is false and never infers it from a failure. Also advertised publicly by organization_support_v1 in feature_tokens.

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`SupportCapabilities`](#supportcapabilities) | OK |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_organization_authority: the context is not organization-scoped; organization_suspended: the organization or membership is suspended; insufficient_platform_authority: a platform context's account is no longer a platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `POST /api/bloem/v2/admin/platform/accounts`

Create an account, optionally on a plan.

Operation ID: `createBloemPlatformAccount`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. With entitlement_template_key and entitlement_template_revision, the account is put on exactly that plan revision in the same request, and applied_entitlement_revision in the response reports it. Without organization_id the account is a direct account in the default organization. It runs Silo's own account creation (as POST /api/v2/admin/users does), then puts the account on the plan; if the plan cannot be applied, the account is deleted again. Unknown fields are ignored.

Request body (required, `application/json`): [`BloemPlatformAccountCreateRequest`](#bloemplatformaccountcreaterequest).

| Status | Body | Meaning |
| --- | --- | --- |
| 201 | [`AdminUserView`](#adminuserview) | Created |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: the body is not valid JSON or exceeds 64 KiB, a field is invalid (the message names it), or entitlement_template_key and a positive entitlement_template_revision are not given together. A password the policy refuses is bad_request with code password_too_short, password_too_long, password_needs_uppercase or password_needs_special, the field-error codes Silo's v2 API gives it, and the message says the rule. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | duplicate: the username or email is already in use. Silo's account rules can also answer 409, such as break_glass_required. |
| 422 | [`BloemNativeError`](README.md#bloemnativeerror) | entitlement_template_unavailable: that plan revision cannot be applied. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 501 | [`BloemNativeError`](README.md#bloemnativeerror) | capability_unsupported: this server's account store cannot manage accounts transactionally. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | entitlements_unavailable: plans are not configured. service_unavailable: the server is too busy to hash the password; retry after Retry-After. tenant_unavailable: the credential could not be checked. |

### `PUT /api/bloem/v2/admin/platform/accounts/{account_id}`

Update an account, optionally moving it to a plan.

Operation ID: `updateBloemPlatformAccount`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. With entitlement_template_key and entitlement_template_revision, the account is put on exactly that plan revision in the same request, and applied_entitlement_revision in the response reports it. Without organization_id the account is a direct account in the default organization. It runs Silo's own account update (as PUT /api/v2/admin/users does, without its If-Match), then applies the plan. Fields left out are not changed; a nullable policy field set to null clears it.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `account_id` | path | string | yes | The account ID. |

Request body (required, `application/json`): [`BloemPlatformAccountUpdateBody`](#bloemplatformaccountupdatebody).

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`AdminUserView`](#adminuserview) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: the body is not valid JSON or exceeds 64 KiB, a field is invalid (the message names it), or entitlement_template_key and a positive entitlement_template_revision are not given together. A password the policy refuses is bad_request with code password_too_short, password_too_long, password_needs_uppercase or password_needs_special, the field-error codes Silo's v2 API gives it, and the message says the rule. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such account. |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | duplicate: the username or email is already in use. Silo's account rules can also answer 409, such as break_glass_required. household_main_disabled: the account is a household login and its main account is disabled; it comes back when the main account is enabled. |
| 422 | [`BloemNativeError`](README.md#bloemnativeerror) | entitlement_template_unavailable: that plan revision cannot be applied. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 501 | [`BloemNativeError`](README.md#bloemnativeerror) | capability_unsupported: this server's account store cannot manage accounts transactionally. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | entitlements_unavailable: plans are not configured. service_unavailable: the server is too busy to hash the password; retry after Retry-After. tenant_unavailable: the credential could not be checked. |

### `GET /api/bloem/v2/admin/platform/accounts/{account_id}/auth-sessions`

List an account's sign-in sessions.

Operation ID: `listBloemPlatformAccountAuthSessions`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. Platform scope: the whole account, whatever its organization.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `account_id` | path | string | yes | The account ID. |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | array of [`AdminUserAuthSessionResponse`](#adminuserauthsessionresponse) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: an invalid account ID or body, a missing profile name, or an invalid max_playback_quality. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such account, or a profile, device or session the account does not have. |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | name_conflict: another profile has this name. primary_profile_protected: the account's main profile cannot be deleted. |
| 422 | [`BloemNativeError`](README.md#bloemnativeerror) | profile_limit_reached: the account's plan allows no more profiles. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `DELETE /api/bloem/v2/admin/platform/accounts/{account_id}/auth-sessions`

End every sign-in session of an account.

Operation ID: `revokeAllBloemPlatformAccountAuthSessions`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. Platform scope: the whole account, whatever its organization. Device sign-ins the account approved that no device has collected yet are withdrawn with them, so such a device cannot collect a session afterwards.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `account_id` | path | string | yes | The account ID. |

| Status | Body | Meaning |
| --- | --- | --- |
| 204 |  | No Content |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: an invalid account ID or body, a missing profile name, or an invalid max_playback_quality. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such account, or a profile, device or session the account does not have. |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | name_conflict: another profile has this name. primary_profile_protected: the account's main profile cannot be deleted. |
| 422 | [`BloemNativeError`](README.md#bloemnativeerror) | profile_limit_reached: the account's plan allows no more profiles. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `DELETE /api/bloem/v2/admin/platform/accounts/{account_id}/auth-sessions/{session_id}`

End one of an account's sign-in sessions.

Operation ID: `revokeBloemPlatformAccountAuthSession`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. Platform scope: the whole account, whatever its organization.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `account_id` | path | string | yes | The account ID. |
| `session_id` | path | string | yes |  |

| Status | Body | Meaning |
| --- | --- | --- |
| 204 |  | No Content |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: an invalid account ID or body, a missing profile name, or an invalid max_playback_quality. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such account, or a profile, device or session the account does not have. |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | name_conflict: another profile has this name. primary_profile_protected: the account's main profile cannot be deleted. |
| 422 | [`BloemNativeError`](README.md#bloemnativeerror) | profile_limit_reached: the account's plan allows no more profiles. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `GET /api/bloem/v2/admin/platform/accounts/{account_id}/devices`

List an account's devices.

Operation ID: `listBloemPlatformAccountDevices`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. Platform scope: the whole account, whatever its organization.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `account_id` | path | string | yes | The account ID. |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | array of [`AdminUserDevice`](#adminuserdevice) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: an invalid account ID or body, a missing profile name, or an invalid max_playback_quality. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such account, or a profile, device or session the account does not have. |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | name_conflict: another profile has this name. primary_profile_protected: the account's main profile cannot be deleted. |
| 422 | [`BloemNativeError`](README.md#bloemnativeerror) | profile_limit_reached: the account's plan allows no more profiles. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `DELETE /api/bloem/v2/admin/platform/accounts/{account_id}/devices/{device_id}`

Remove an account's device.

Operation ID: `deleteBloemPlatformAccountDevice`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. Platform scope: the whole account, whatever its organization.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `account_id` | path | string | yes | The account ID. |
| `device_id` | path | string | yes |  |

| Status | Body | Meaning |
| --- | --- | --- |
| 204 |  | No Content |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: an invalid account ID or body, a missing profile name, or an invalid max_playback_quality. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such account, or a profile, device or session the account does not have. |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | name_conflict: another profile has this name. primary_profile_protected: the account's main profile cannot be deleted. |
| 422 | [`BloemNativeError`](README.md#bloemnativeerror) | profile_limit_reached: the account's plan allows no more profiles. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `GET /api/bloem/v2/admin/platform/accounts/{account_id}/household-login-cap`

Read a household's login cap and its logins now.

Operation ID: `getBloemPlatformHouseholdLoginCap`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. A household's login cap is the most household logins its main account may have, counting logins made fresh and those moved from a profile. Once the household has that many, creating a login or moving a profile to a login is refused with 409 household_login_cap_reached. Lowering the cap below the logins a household has leaves them working and blocks new ones (over_cap). Moving a login back to a profile is never refused. Without a cap only the household's places limit its logins.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `account_id` | path | string | yes | The account ID. |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemHouseholdLoginCapView`](#bloemhouseholdlogincapview) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: an invalid account ID. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such account. household_login_cap_not_found: the account has no login cap. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `PUT /api/bloem/v2/admin/platform/accounts/{account_id}/household-login-cap`

Set a household's login cap on its main account.

Operation ID: `setBloemPlatformHouseholdLoginCap`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. A household's login cap is the most household logins its main account may have, counting logins made fresh and those moved from a profile. Once the household has that many, creating a login or moving a profile to a login is refused with 409 household_login_cap_reached. Lowering the cap below the logins a household has leaves them working and blocks new ones (over_cap). Moving a login back to a profile is never refused. Without a cap only the household's places limit its logins. Setting it again replaces the value; 0 allows no logins.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `account_id` | path | string | yes | The main account's ID. |

Request body (required, `application/json`): [`BloemHouseholdLoginCapRequest`](#bloemhouseholdlogincaprequest).

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemHouseholdLoginCapView`](#bloemhouseholdlogincapview) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: an invalid account ID, a body that is not valid JSON or exceeds 4 KiB, or max_logins missing or negative. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such account. |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | household_nested: the account is itself a login. household_main_ineligible: an admin account cannot have logins. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `DELETE /api/bloem/v2/admin/platform/accounts/{account_id}/household-login-cap`

Remove a household's login cap.

Operation ID: `deleteBloemPlatformHouseholdLoginCap`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. A household's login cap is the most household logins its main account may have, counting logins made fresh and those moved from a profile. Once the household has that many, creating a login or moving a profile to a login is refused with 409 household_login_cap_reached. Lowering the cap below the logins a household has leaves them working and blocks new ones (over_cap). Moving a login back to a profile is never refused. Without a cap only the household's places limit its logins. Removing a cap that is not there succeeds, so a repeated request is safe.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `account_id` | path | string | yes | The account ID. |

| Status | Body | Meaning |
| --- | --- | --- |
| 204 |  | No Content |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: an invalid account ID. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `GET /api/bloem/v2/admin/platform/accounts/{account_id}/household-pool`

Read a household's shared pool and what it uses now.

Operation ID: `getBloemPlatformHouseholdPool`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. A household is a main account and its household logins. Its shared pool is the concurrent streams and transcodes all of them draw on together while they play, beside each account's own limits; a start that the pool has no room for is refused as the account's own stream or transcode limit is. 0 is unlimited. The pool applies only while the main account has at least one login, so a household of one plays as it always has. Streams and transcodes in use are the live playback reservations of the main account and its logins.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `account_id` | path | string | yes | The account ID. |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemHouseholdPoolView`](#bloemhouseholdpoolview) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: an invalid account ID. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such account. household_pool_not_found: the account has no pool. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `PUT /api/bloem/v2/admin/platform/accounts/{account_id}/household-pool`

Set a household's shared pool on its main account.

Operation ID: `setBloemPlatformHouseholdPool`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. A household is a main account and its household logins. Its shared pool is the concurrent streams and transcodes all of them draw on together while they play, beside each account's own limits; a start that the pool has no room for is refused as the account's own stream or transcode limit is. 0 is unlimited. The pool applies only while the main account has at least one login, so a household of one plays as it always has. Streams and transcodes in use are the live playback reservations of the main account and its logins. Setting it again replaces both values.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `account_id` | path | string | yes | The main account's ID. |

Request body (required, `application/json`): [`BloemHouseholdPoolRequest`](#bloemhouseholdpoolrequest).

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemHouseholdPoolView`](#bloemhouseholdpoolview) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: an invalid account ID, a body that is not valid JSON or exceeds 4 KiB, or max_streams or max_transcodes missing or negative (the message names it). |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such account. |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | household_nested: the account is itself a login. household_main_ineligible: an admin account cannot have logins. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `DELETE /api/bloem/v2/admin/platform/accounts/{account_id}/household-pool`

Remove a household's shared pool.

Operation ID: `deleteBloemPlatformHouseholdPool`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. A household is a main account and its household logins. Its shared pool is the concurrent streams and transcodes all of them draw on together while they play, beside each account's own limits; a start that the pool has no room for is refused as the account's own stream or transcode limit is. 0 is unlimited. The pool applies only while the main account has at least one login, so a household of one plays as it always has. Streams and transcodes in use are the live playback reservations of the main account and its logins. Removing a pool that is not there succeeds, so a repeated request is safe.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `account_id` | path | string | yes | The account ID. |

| Status | Body | Meaning |
| --- | --- | --- |
| 204 |  | No Content |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: an invalid account ID. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `GET /api/bloem/v2/admin/platform/accounts/{account_id}/logins`

List an account's household logins.

Operation ID: `listBloemPlatformHouseholdLogins`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. A household login signs in with its own username and password and has its own profiles, devices and sessions. It sits in the main account's access group and organization, with its own limits on top, and follows the main account when it moves group. It is enabled only while the main account is: disabling the main account disables and signs out its logins, and enabling it brings back only those. It is deleted with the main account. Every other operation on a login (password, limits, profiles, devices, sessions, delete) is the ordinary account operation on the login's own ID. Oldest first; an account without logins answers an empty list.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `account_id` | path | string | yes | The account ID. |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemHouseholdLoginListResponse`](#bloemhouseholdloginlistresponse) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: an invalid account ID. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such main account. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `POST /api/bloem/v2/admin/platform/accounts/{account_id}/logins`

Create a household login for an account.

Operation ID: `createBloemPlatformHouseholdLogin`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. A household login signs in with its own username and password and has its own profiles, devices and sessions. It sits in the main account's access group and organization, with its own limits on top, and follows the main account when it moves group. It is enabled only while the main account is: disabling the main account disables and signs out its logins, and enabling it brings back only those. It is deleted with the main account. Every other operation on a login (password, limits, profiles, devices, sessions, delete) is the ordinary account operation on the login's own ID. The login starts with one profile named profile_name. Under a disabled main account it starts disabled, with household_disabled true. On Silo 0 is unlimited for streams and transcodes, so a login without transcodes sends transcode_allowed false and no max_transcodes.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `account_id` | path | string | yes | The main account's ID. |

Request body (required, `application/json`): [`BloemHouseholdLoginCreateRequest`](#bloemhouseholdlogincreaterequest).

| Status | Body | Meaning |
| --- | --- | --- |
| 201 | [`BloemHouseholdLoginView`](#bloemhouseholdloginview) | Created |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: the body is not valid JSON or exceeds 16 KiB, or a field is invalid (the message names it): a username, a profile name and a password the server's password policy accepts are required, and max_streams and max_profiles must be at least 1. A password the policy refuses is bad_request with code password_too_short, password_too_long, password_needs_uppercase or password_needs_special, the field-error codes Silo's v2 API gives it, and the message says the rule. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such main account. |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | household_nested: the account is itself a login. household_main_ineligible: an admin account cannot have logins. household_login_cap_reached: the household already has as many logins as its login cap allows (the message names both numbers). email_in_use: another account, the main account included, already uses the email address. duplicate: the username is already in use. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 501 | [`BloemNativeError`](README.md#bloemnativeerror) | capability_unsupported: this server's account store cannot create accounts and profiles transactionally. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | service_unavailable: the server is too busy to hash the password; retry after Retry-After. tenant_unavailable: the credential could not be checked. |

### `POST /api/bloem/v2/admin/platform/accounts/{account_id}/logins/move-profile`

Give one of an account's profiles a household login of its own.

Operation ID: `moveBloemPlatformProfileToHouseholdLogin`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. A move keeps the profile's ID and everything it holds: watch history and progress, lists, ratings, collections, settings and PIN. It ends the sign-ins and device registrations the account it leaves had as that profile, so the person signs in to the account it joins. It is one transaction: it completes, or both accounts stay as they were. It never changes either account's limits; the caller makes room first. The login is created as the create route creates one, with the profile as its only profile and its primary, and the profile leaves the main account. Under a disabled main account the login starts disabled, with household_disabled true.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `account_id` | path | string | yes | The main account's ID. |

Request body (required, `application/json`): [`BloemHouseholdLoginMoveProfileRequest`](#bloemhouseholdloginmoveprofilerequest).

| Status | Body | Meaning |
| --- | --- | --- |
| 201 | [`BloemHouseholdLoginView`](#bloemhouseholdloginview) | Created |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: the body is not valid JSON or exceeds 16 KiB, or a field is invalid (the message names it): a profile_id, a username and a password the server's password policy accepts are required, and max_streams and max_profiles must be at least 1. A password the policy refuses is bad_request with code password_too_short, password_too_long, password_needs_uppercase or password_needs_special, the field-error codes Silo's v2 API gives it, and the message says the rule. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such main account. profile_not_found: the main account has no such profile. |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | household_login_cap_reached: the household already has as many logins as its login cap allows. email_in_use: another account, the main account included, already uses the email address. primary_profile: the main account's primary profile cannot move. restricted_profile: a profile with parental limits (a child profile, library limits, a rating or age limit, requests blocked) cannot have a login of its own, since as its login's main profile it would manage its own limits. household_nested: the account is itself a login. household_main_ineligible: an admin account cannot have logins. duplicate: the username or email is already in use. profile_conflict: the new login could not take the profile. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 501 | [`BloemNativeError`](README.md#bloemnativeerror) | capability_unsupported: this server's account store cannot create accounts and profiles transactionally. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | service_unavailable: the server is too busy to hash the password; retry after Retry-After. tenant_unavailable: the credential could not be checked. |

### `POST /api/bloem/v2/admin/platform/accounts/{account_id}/logins/{login_id}/move-to-main`

Make a household login's profiles the main account's again and delete the login.

Operation ID: `moveBloemPlatformHouseholdLoginToMain`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. A move keeps the profile's ID and everything it holds: watch history and progress, lists, ratings, collections, settings and PIN. It ends the sign-ins and device registrations the account it leaves had as that profile, so the person signs in to the account it joins. It is one transaction: it completes, or both accounts stay as they were. It never changes either account's limits; the caller makes room first. Every profile of the login joins the main account as an ordinary profile (never its primary), then the login is deleted as any account is: its sign-ins revoked and its deletion audited.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `account_id` | path | string | yes | The main account's ID. |
| `login_id` | path | string | yes | The login's account ID. |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemHouseholdLoginMoveToMainResponse`](#bloemhouseholdloginmovetomainresponse) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: an invalid account or login ID. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | login_not_found: the account has no such login. |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | profile_limit: the main account's profile limit has no room for the login's profiles. profile_name_conflict: the main account already has a profile named like one of the login's (names are unique per account, ignoring case). profile_conflict: the main account already has one of the profiles. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 501 | [`BloemNativeError`](README.md#bloemnativeerror) | capability_unsupported: this server's account store cannot change accounts transactionally. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `GET /api/bloem/v2/admin/platform/accounts/{account_id}/profiles`

List an account's profiles.

Operation ID: `listBloemPlatformAccountProfiles`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. Platform scope: the whole account, whatever its organization.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `account_id` | path | string | yes | The account ID. |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | array of [`ProfileView`](#profileview) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: an invalid account ID or body, a missing profile name, or an invalid max_playback_quality. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such account, or a profile, device or session the account does not have. |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | name_conflict: another profile has this name. primary_profile_protected: the account's main profile cannot be deleted. |
| 422 | [`BloemNativeError`](README.md#bloemnativeerror) | profile_limit_reached: the account's plan allows no more profiles. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `POST /api/bloem/v2/admin/platform/accounts/{account_id}/profiles`

Create a profile for an account.

Operation ID: `createBloemPlatformAccountProfile`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. Platform scope: the whole account, whatever its organization.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `account_id` | path | string | yes | The account ID. |

Request body (required, `application/json`): [`ProfileCreateRequest`](#profilecreaterequest).

| Status | Body | Meaning |
| --- | --- | --- |
| 201 | [`ProfileView`](#profileview) | Created |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: an invalid account ID or body, a missing profile name, or an invalid max_playback_quality. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such account, or a profile, device or session the account does not have. |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | name_conflict: another profile has this name. primary_profile_protected: the account's main profile cannot be deleted. |
| 422 | [`BloemNativeError`](README.md#bloemnativeerror) | profile_limit_reached: the account's plan allows no more profiles. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `PUT /api/bloem/v2/admin/platform/accounts/{account_id}/profiles/{profile_id}`

Change an account's profile.

Operation ID: `updateBloemPlatformAccountProfile`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. Platform scope: the whole account, whatever its organization.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `account_id` | path | string | yes | The account ID. |
| `profile_id` | path | string | yes |  |

Request body (required, `application/json`): [`ProfileUpdateRequest`](#profileupdaterequest).

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`ProfileView`](#profileview) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: an invalid account ID or body, a missing profile name, or an invalid max_playback_quality. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such account, or a profile, device or session the account does not have. |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | name_conflict: another profile has this name. primary_profile_protected: the account's main profile cannot be deleted. |
| 422 | [`BloemNativeError`](README.md#bloemnativeerror) | profile_limit_reached: the account's plan allows no more profiles. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `DELETE /api/bloem/v2/admin/platform/accounts/{account_id}/profiles/{profile_id}`

Delete an account's profile.

Operation ID: `deleteBloemPlatformAccountProfile`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. Platform scope: the whole account, whatever its organization.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `account_id` | path | string | yes | The account ID. |
| `profile_id` | path | string | yes |  |

| Status | Body | Meaning |
| --- | --- | --- |
| 204 |  | No Content |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: an invalid account ID or body, a missing profile name, or an invalid max_playback_quality. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such account, or a profile, device or session the account does not have. |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | name_conflict: another profile has this name. primary_profile_protected: the account's main profile cannot be deleted. |
| 422 | [`BloemNativeError`](README.md#bloemnativeerror) | profile_limit_reached: the account's plan allows no more profiles. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `GET /api/bloem/v2/admin/platform/library-figures`

Read item counts for every library.

Operation ID: `getBloemLibraryFigures`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys and organization contexts are refused. Counts every library, enabled or not, in one read-only snapshot: no titles, paths or accounts. A full count of a large catalog takes about a second, so cache the result rather than poll. Responses are not cacheable.

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemLibraryFigures`](#bloemlibraryfigures) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: query parameters were sent. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator; forbidden: the API key's scopes exclude this route. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | library_figures_unavailable: the database is unavailable or the count timed out; tenant_unavailable or service_unavailable: the credential could not be checked. |

### `GET /api/bloem/v2/admin/platform/new-arrivals`

List recent additions to libraries.

Operation ID: `getBloemNewArrivals`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys and organization contexts are refused. Query: days (1-31, default 7), limit (1-50, default 20) and any number of library IDs (default every enabled library; disabled libraries never count). Lists films first seen in a chosen library inside the window and series with episodes first seen there, newest first: titles and years only, no paths, files or accounts. Responses are not cacheable.

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemNewArrivals`](#bloemnewarrivals) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: days, limit or a library ID is out of range, or an unknown query parameter was sent. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator; forbidden: the API key's scopes exclude this route. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | new_arrivals_unavailable: the database is unavailable or the read timed out; tenant_unavailable or service_unavailable: the credential could not be checked. |

### `GET /api/bloem/v2/admin/platform/organizations/`

Page organizations with current summary counts.

Operation ID: `listBloemPlatformOrganizations`.
Credentials: `bloemPlatformContext`.

Requires a current platform administrative context, except where the security alternatives explicitly admit a scoped API key. Originating login session and live platform authority are revalidated. Organizations are ordered by case-insensitive name; next_cursor is omitted on the last page.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `query` | query | string |  | Case-insensitive substring of the organization name or slug. |
| `status` | query | string: `initializing`, `active`, `suspended` |  | Organization status filter. |
| `cursor` | query | string |  | Opaque next_cursor from the previous page. |
| `limit` | query | integer |  | Page size from 1 to 200; defaults to 50. |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemPlatformOrganizationsResponse`](#bloemplatformorganizationsresponse) | OK |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the context is not platform-scoped or its account is no longer a platform administrator; organization_suspended: an organization context names a suspended organization or membership. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed: limit is outside 1 to 200, status is unknown or cursor is invalid. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `POST /api/bloem/v2/admin/platform/organizations/`

Create an organization for an existing owner account.

Operation ID: `createBloemPlatformOrganization`.
Credentials: `bloemPlatformContext`.

Requires a current platform administrative context, except where the security alternatives explicitly admit a scoped API key. Originating login session and live platform authority are revalidated. JSON decoding rejects unknown fields, trailing JSON and bodies exceeding 32 KiB. expected_revision fields are JSON preconditions; these handlers do not use If-Match.

Request body (required, `application/json`): [`BloemPlatformOrganizationCreate`](#bloemplatformorganizationcreate).

| Status | Body | Meaning |
| --- | --- | --- |
| 201 | [`BloemPlatformOrganizationResponse`](#bloemplatformorganizationresponse) | Created |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: invalid JSON, unknown fields, trailing JSON or an administrative body exceeding 32 KiB. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the context is not platform-scoped or its account is no longer a platform administrator; organization_suspended: an organization context names a suspended organization or membership. |
| 409 | [`BloemNativeRevisionConflict`](#bloemnativerevisionconflict) | organization_slug_conflict: the slug is already in use; membership_conflict: the owner membership conflicts with existing state. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed: name or slug is invalid, or owner_account_id does not identify an enabled account. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `GET /api/bloem/v2/admin/platform/organizations/{id}/`

Read an organization summary.

Operation ID: `getBloemPlatformOrganization`.
Credentials: `bloemPlatformContext`.

Requires a current platform administrative context, except where the security alternatives explicitly admit a scoped API key. Originating login session and live platform authority are revalidated.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string (uuid) | yes |  |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemOrganizationSummaryResponse`](#bloemorganizationsummaryresponse) | OK |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the context is not platform-scoped or its account is no longer a platform administrator; organization_suspended: an organization context names a suspended organization or membership. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: the organization ID is malformed or the organization does not exist. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `PATCH /api/bloem/v2/admin/platform/organizations/{id}/`

Change organization name or slug.

Operation ID: `updateBloemPlatformOrganization`.
Credentials: `bloemPlatformContext`.

Requires a current platform administrative context, except where the security alternatives explicitly admit a scoped API key. Originating login session and live platform authority are revalidated. JSON decoding rejects unknown fields, trailing JSON and bodies exceeding 32 KiB. expected_revision fields are JSON preconditions; these handlers do not use If-Match. At least one of name or slug is required.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string (uuid) | yes |  |

Request body (required, `application/json`): [`BloemPlatformOrganizationUpdate`](#bloemplatformorganizationupdate).

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemPlatformOrganizationResponse`](#bloemplatformorganizationresponse) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: invalid JSON, unknown fields, trailing JSON or an administrative body exceeding 32 KiB. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the context is not platform-scoped or its account is no longer a platform administrator; organization_suspended: an organization context names a suspended organization or membership. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: the organization ID is malformed or the organization does not exist. |
| 409 | [`BloemNativeRevisionConflict`](#bloemnativerevisionconflict) | authorization_state_changed: expected_revision is not the organization's policy_revision; current_revision carries the current value. organization_slug_conflict: the slug is already in use. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed: expected_revision is not positive, neither name nor slug is present, or a value is invalid. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `GET /api/bloem/v2/admin/platform/organizations/{id}/adult-entitlement`

Read whether an organization is entitled to the federated adult bridge.

Operation ID: `getBloemPlatformOrganizationAdultEntitlement`.
Credentials: `bloemPlatformContext`.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string (uuid) | yes |  |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemAdultOrgEntitlementResponse`](#bloemadultorgentitlementresponse) | OK |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the context is not platform-scoped or its account is no longer a platform administrator; organization_suspended: an organization context names a suspended organization or membership. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: resource is invalid, absent or hidden from this administrative scope. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `PUT /api/bloem/v2/admin/platform/organizations/{id}/adult-entitlement`

Enable or disable an organization's federated adult bridge entitlement.

Operation ID: `setBloemPlatformOrganizationAdultEntitlement`.
Credentials: `bloemPlatformContext`.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string (uuid) | yes |  |

Request body (required, `application/json`): [`BloemAdultOrgEntitlementRequest`](#bloemadultorgentitlementrequest).

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemAdultOrgEntitlementResponse`](#bloemadultorgentitlementresponse) | OK |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the context is not platform-scoped or its account is no longer a platform administrator; organization_suspended: an organization context names a suspended organization or membership. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: resource is invalid, absent or hidden from this administrative scope. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `GET /api/bloem/v2/admin/platform/organizations/{id}/branding`

Read an organization's branding.

Operation ID: `getBloemPlatformOrganizationBranding`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string | yes | The organization ID (UUID). A malformed or unknown ID is not_found. |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemOrganizationBranding`](#bloemorganizationbranding) | OK |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such organization (a malformed ID answers the same). |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | default_organization: the default organization uses the server's branding settings. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `PUT /api/bloem/v2/admin/platform/organizations/{id}/branding`

Change an organization's branding.

Operation ID: `updateBloemPlatformOrganizationBranding`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string | yes | The organization ID (UUID). |

Request body (required, `application/json`): [`BloemOrganizationBrandingUpdate`](#bloemorganizationbrandingupdate).

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemOrganizationBranding`](#bloemorganizationbranding) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_json: the body is not valid JSON. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such organization (a malformed ID answers the same). |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | default_organization: the default organization uses the server's branding settings. |
| 422 | [`BloemNativeError`](README.md#bloemnativeerror) | validation: invalid branding fields. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `PUT /api/bloem/v2/admin/platform/organizations/{id}/branding/assets/{kind}`

Upload an organization's branding image.

Operation ID: `uploadBloemPlatformOrganizationBrandingAsset`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string | yes | The organization ID (UUID). |
| `kind` | path | string: `wordmark`, `mark`, `favicon`, `login_bg` | yes | Branding asset slot |

Request body (required, `multipart/form-data`): [`BloemOrganizationBrandingAssetForm`](#bloemorganizationbrandingassetform).

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemOrganizationBrandingAssetResponse`](#bloemorganizationbrandingassetresponse) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: an unknown kind, a malformed form, or an unsupported image. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such organization (a malformed ID answers the same). |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | default_organization: the default organization uses the server's branding settings. |
| 413 | [`BloemNativeError`](README.md#bloemnativeerror) | too_large: the image exceeds the kind's limit. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | unavailable: asset storage is not configured. |

### `DELETE /api/bloem/v2/admin/platform/organizations/{id}/branding/assets/{kind}`

Remove an organization's branding image.

Operation ID: `deleteBloemPlatformOrganizationBrandingAsset`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string | yes | The organization ID (UUID). |
| `kind` | path | string: `wordmark`, `mark`, `favicon`, `login_bg` | yes | Branding asset slot |

| Status | Body | Meaning |
| --- | --- | --- |
| 204 |  | No Content |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: an unknown kind. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such organization (a malformed ID answers the same). |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | default_organization: the default organization uses the server's branding settings. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `GET /api/bloem/v2/admin/platform/organizations/{id}/domains`

List an organization's registered domains.

Operation ID: `listBloemPlatformOrganizationDomains`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string | yes | The organization ID (UUID). A malformed or unknown ID is not_found. |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemOrganizationDomainsResponse`](#bloemorganizationdomainsresponse) | OK |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such organization (a malformed ID answers the same). |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `POST /api/bloem/v2/admin/platform/organizations/{id}/domains`

Register a domain to an organization.

Operation ID: `addBloemPlatformOrganizationDomain`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string | yes | The organization ID (UUID). |

Request body (required, `application/json`): [`BloemOrganizationDomainRequest`](#bloemorganizationdomainrequest).

| Status | Body | Meaning |
| --- | --- | --- |
| 201 | [`BloemOrganizationDomainResponse`](#bloemorganizationdomainresponse) | Created |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_json: the body is not valid JSON. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such organization (a malformed ID answers the same). |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | domain_taken: the host is already registered. |
| 422 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_host: a host is a lower-case name with at least one dot, without scheme, port or path. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `DELETE /api/bloem/v2/admin/platform/organizations/{id}/domains/{host}`

Unregister a domain from an organization.

Operation ID: `removeBloemPlatformOrganizationDomain`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string | yes | The organization ID (UUID). |
| `host` | path | string | yes | A host registered to the organization, such as main.example.com. |

| Status | Body | Meaning |
| --- | --- | --- |
| 204 |  | No Content |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such organization, or it has no such domain. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `PUT /api/bloem/v2/admin/platform/organizations/{id}/domains/{host}/primary`

Make a domain the organization's primary.

Operation ID: `setBloemPlatformOrganizationPrimaryDomain`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string | yes | The organization ID (UUID). |
| `host` | path | string | yes | A host registered to the organization, such as main.example.com. |

| Status | Body | Meaning |
| --- | --- | --- |
| 204 |  | No Content |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such organization, or it has no such domain. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `GET /api/bloem/v2/admin/platform/organizations/{id}/entitlement`

Read the managed organization entitlement.

Operation ID: `getBloemPlatformOrganizationEntitlement`.
Credentials: `bloemPlatformContext`.

Requires a current platform administrative context, except where the security alternatives explicitly admit a scoped API key. Originating login session and live platform authority are revalidated.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string (uuid) | yes |  |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemOrganizationEntitlementRead`](#bloemorganizationentitlementread) | OK |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the context is not platform-scoped or its account is no longer a platform administrator; organization_suspended: an organization context names a suspended organization or membership. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: the organization ID is malformed, or the organization does not exist or is not externally provisioned. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization is unavailable; entitlements_unavailable: entitlement administration is unavailable. |

### `POST /api/bloem/v2/admin/platform/organizations/{id}/entitlement/apply`

Apply a pinned entitlement template.

Operation ID: `applyBloemOrganizationEntitlement`.
Credentials: `bloemPlatformContext`.

Requires a current platform administrative context, except where the security alternatives explicitly admit a scoped API key. Originating login session and live platform authority are revalidated. JSON decoding rejects unknown fields, trailing JSON and bodies exceeding 32 KiB. expected_revision fields are JSON preconditions; these handlers do not use If-Match. Select an explicit template key and positive revision. Dry-run returns both dry_run_token and confirmation_token (the same bound expiring token). Apply requires a confirmation token (dry_run_token is its alias) and a body idempotency_key of at most 200 characters; changes since preview return 409 confirmation_stale. Apply returns the result directly, without a result wrapper. The confirmation token is checked before the idempotency receipt, so a repeat after the token expires returns 422. Repeating an apply with the same idempotency_key returns the original result without applying again. A header key that differs from the body's returns 409 idempotency_key_conflict.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string (uuid) | yes |  |
| `Idempotency-Key` | header | string |  | The command's idempotency_key, sent as a header. When the body also carries idempotency_key, the two must match. |

Request body (required, `application/json`): [`BloemEntitlementApplyRequest`](#bloementitlementapplyrequest).

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemEntitlementApplyResponse`](#bloementitlementapplyresponse) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: invalid JSON, unknown fields, trailing JSON or an administrative body exceeding 32 KiB. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the context is not platform-scoped or its account is no longer a platform administrator; organization_suspended: an organization context names a suspended organization or membership. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: the organization ID is malformed, or the organization does not exist or is not externally provisioned. The template revision may also not exist. |
| 409 | [`BloemNativeRevisionConflict`](#bloemnativerevisionconflict) | confirmation_stale: the preview no longer matches current state, dry-run again; revision_conflict: this idempotency_key was already used for a different template selection. managed_cohort_immutable: the organization's managed cohort group cannot be changed to this template. idempotency_key_conflict: the Idempotency-Key header differs from the body's idempotency_key. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) or [`BloemNativeError`](README.md#bloemnativeerror) | validation_failed with fields: the template selection, confirmation_token or idempotency_key is missing or invalid, or the confirmation token is expired or bound to another target or actor. template_unavailable without fields: the template revision is disabled or archived. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization is unavailable; entitlements_unavailable: entitlement administration is unavailable. |

### `GET /api/bloem/v2/admin/platform/organizations/{id}/entitlement/audit`

Read organization entitlement audit history.

Operation ID: `listBloemPlatformOrganizationEntitlementAudit`.
Credentials: `bloemPlatformContext`.

Requires a current platform administrative context, except where the security alternatives explicitly admit a scoped API key. Originating login session and live platform authority are revalidated. Returns at most 200 events, newest first. An unknown organization returns an empty list.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string (uuid) | yes |  |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemEntitlementAuditResponse`](#bloementitlementauditresponse) | OK |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the context is not platform-scoped or its account is no longer a platform administrator; organization_suspended: an organization context names a suspended organization or membership. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: the organization ID is malformed. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization is unavailable; entitlements_unavailable: entitlement administration is unavailable. |

### `POST /api/bloem/v2/admin/platform/organizations/{id}/entitlement/dry-run`

Preview a pinned entitlement template.

Operation ID: `previewBloemOrganizationEntitlement`.
Credentials: `bloemPlatformContext`.

Requires a current platform administrative context, except where the security alternatives explicitly admit a scoped API key. Originating login session and live platform authority are revalidated. JSON decoding rejects unknown fields, trailing JSON and bodies exceeding 32 KiB. expected_revision fields are JSON preconditions; these handlers do not use If-Match. Select an explicit template key and positive revision. Dry-run returns both dry_run_token and confirmation_token (the same bound expiring token). Apply requires a confirmation token (dry_run_token is its alias) and a body idempotency_key of at most 200 characters; changes since preview return 409 confirmation_stale. Apply returns the result directly, without a result wrapper.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string (uuid) | yes |  |

Request body (required, `application/json`): [`BloemEntitlementApplyRequest`](#bloementitlementapplyrequest).

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemEntitlementDryRunResponse`](#bloementitlementdryrunresponse) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: invalid JSON, unknown fields, trailing JSON or an administrative body exceeding 32 KiB. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the context is not platform-scoped or its account is no longer a platform administrator; organization_suspended: an organization context names a suspended organization or membership. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: the organization ID is malformed, or the organization does not exist or is not externally provisioned. The template revision may also not exist. |
| 409 | [`BloemNativeRevisionConflict`](#bloemnativerevisionconflict) | managed_cohort_immutable: the organization's managed cohort group cannot be changed to this template. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) or [`BloemNativeError`](README.md#bloemnativeerror) | validation_failed with fields: template_key or template_revision is missing. template_unavailable without fields: the template revision is disabled or archived. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization is unavailable; entitlements_unavailable: entitlement administration is unavailable. |

### `GET /api/bloem/v2/admin/platform/organizations/{id}/issue-reporting`

Read whether an organization's viewers may report issues.

Operation ID: `getBloemPlatformOrganizationIssueReporting`.
Credentials: `bloemPlatformContext`.

Requires a current platform administrative context, except where the security alternatives explicitly admit a scoped API key. Originating login session and live platform authority are revalidated. Silo's Issues settings are the platform switch: an organization's viewers report only while both are on. An organization never set reports.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string (uuid) | yes |  |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemPlatformIssueReporting`](#bloemplatformissuereporting) | OK |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the context is not platform-scoped or its account is no longer a platform administrator; organization_suspended: an organization context names a suspended organization or membership. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: the organization ID is malformed or the organization does not exist. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `PUT /api/bloem/v2/admin/platform/organizations/{id}/issue-reporting`

Turn an organization's issue reporting on or off.

Operation ID: `setBloemPlatformOrganizationIssueReporting`.
Credentials: `bloemPlatformContext`.

Requires a current platform administrative context, except where the security alternatives explicitly admit a scoped API key. Originating login session and live platform authority are revalidated. Silo's Issues settings are the platform switch: an organization's viewers report only while both are on. An organization never set reports.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string (uuid) | yes |  |

Request body (required, `application/json`): [`BloemPlatformIssueReporting`](#bloemplatformissuereporting).

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemPlatformIssueReporting`](#bloemplatformissuereporting) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: invalid JSON, unknown fields, trailing JSON or an administrative body exceeding 32 KiB. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the context is not platform-scoped or its account is no longer a platform administrator; organization_suspended: an organization context names a suspended organization or membership. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: the organization ID is malformed or the organization does not exist. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed: enabled is missing. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `GET /api/bloem/v2/admin/platform/organizations/{id}/libraries`

List platform libraries and their grant status for an organization.

Operation ID: `listBloemPlatformOrganizationLibraries`.
Credentials: `bloemPlatformContext`.

Requires a current platform administrative context, except where the security alternatives explicitly admit a scoped API key. Originating login session and live platform authority are revalidated. Returns only platform-owned libraries; private organization libraries are excluded.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string (uuid) | yes |  |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemPlatformOrgLibrariesOutput`](#bloemplatformorglibrariesoutput) | OK |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the context is not platform-scoped or its account is no longer a platform administrator; organization_suspended: an organization context names a suspended organization or membership. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: resource is invalid, absent or hidden from this administrative scope. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `PUT /api/bloem/v2/admin/platform/organizations/{id}/libraries/{folder_id}`

Grant a platform-owned library to an organization.

Operation ID: `grantBloemPlatformOrganizationLibrary`.
Credentials: `bloemPlatformContext`.

Requires a current platform administrative context, except where the security alternatives explicitly admit a scoped API key. Originating login session and live platform authority are revalidated. Idempotently creates or reactivates the organization entitlement and bumps policy_revision.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string (uuid) | yes |  |
| `folder_id` | path | integer (int64) | yes |  |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`PlatformLibraryGrantResult`](#platformlibrarygrantresult) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: folder_id is not a positive integer or is not a platform library. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the context is not platform-scoped or its account is no longer a platform administrator; organization_suspended: an organization context names a suspended organization or membership. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: resource is invalid, absent or hidden from this administrative scope. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `DELETE /api/bloem/v2/admin/platform/organizations/{id}/libraries/{folder_id}`

Revoke a platform-owned library from an organization.

Operation ID: `revokeBloemPlatformOrganizationLibrary`.
Credentials: `bloemPlatformContext`.

Requires a current platform administrative context, except where the security alternatives explicitly admit a scoped API key. Originating login session and live platform authority are revalidated. Idempotently revokes the entitlement, prunes the folder from organization-scoped access groups and overrides, and bumps policy_revision.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string (uuid) | yes |  |
| `folder_id` | path | integer (int64) | yes |  |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`PlatformLibraryRevokeResult`](#platformlibraryrevokeresult) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: folder_id is not a positive integer or is not a platform library. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the context is not platform-scoped or its account is no longer a platform administrator; organization_suspended: an organization context names a suspended organization or membership. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: resource is invalid, absent or hidden from this administrative scope. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `PATCH /api/bloem/v2/admin/platform/organizations/{id}/limits`

Change seats and shared conversions for any organization.

Operation ID: `updateBloemPlatformOrganizationLimits`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string | yes | The tenant's organization ID (UUID). |

Request body (required, `application/json`): [`BloemTenantLimits`](#bloemtenantlimits).

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`TenantResponse`](#tenantresponse) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_json: the body is not valid JSON. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such organization (a malformed ID answers the same). |
| 422 | [`BloemNativeError`](README.md#bloemnativeerror) | validation: slots must be at least 1 and transcodes 0 or more. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `GET /api/bloem/v2/admin/platform/organizations/{id}/memberships`

Page an organization membership directory.

Operation ID: `listBloemPlatformOrganizationMemberships`.
Credentials: `bloemPlatformContext`.

Requires a current platform administrative context, except where the security alternatives explicitly admit a scoped API key. Originating login session and live platform authority are revalidated. Memberships are ordered by account ID; next_cursor is omitted on the last page. An unknown organization returns an empty page.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string (uuid) | yes |  |
| `cursor` | query | string |  | Opaque next_cursor from the previous page. |
| `limit` | query | integer |  | Page size from 1 to 200; defaults to 50. |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemPlatformMembershipsResponse`](#bloemplatformmembershipsresponse) | OK |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the context is not platform-scoped or its account is no longer a platform administrator; organization_suspended: an organization context names a suspended organization or membership. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: the organization ID is malformed. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed: limit is outside 1 to 200 or cursor is invalid. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `POST /api/bloem/v2/admin/platform/organizations/{id}/memberships`

Create an organization membership for an existing account.

Operation ID: `createBloemPlatformOrganizationMembership`.
Credentials: `bloemPlatformContext`.

Requires a current platform administrative context, except where the security alternatives explicitly admit a scoped API key. Originating login session and live platform authority are revalidated. JSON decoding rejects unknown fields, trailing JSON and bodies exceeding 32 KiB. expected_revision fields are JSON preconditions; these handlers do not use If-Match.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string (uuid) | yes |  |

Request body (required, `application/json`): [`BloemPlatformMembershipCreate`](#bloemplatformmembershipcreate).

| Status | Body | Meaning |
| --- | --- | --- |
| 201 | [`BloemPlatformMembershipResponse`](#bloemplatformmembershipresponse) | Created |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: invalid JSON, unknown fields, trailing JSON or an administrative body exceeding 32 KiB. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the context is not platform-scoped or its account is no longer a platform administrator; organization_suspended: an organization context names a suspended organization or membership. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: the organization ID is malformed or the organization does not exist. |
| 409 | [`BloemNativeRevisionConflict`](#bloemnativerevisionconflict) | authorization_state_changed: expected_revision is not the organization's policy_revision; current_revision carries the current value. membership_conflict: the account is already a member. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed: a field is invalid, or account_id does not identify an existing account. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `PATCH /api/bloem/v2/admin/platform/organizations/{id}/memberships/{membership_id}`

Change a membership role or status.

Operation ID: `updateBloemPlatformOrganizationMembership`.
Credentials: `bloemPlatformContext`.

Requires a current platform administrative context, except where the security alternatives explicitly admit a scoped API key. Originating login session and live platform authority are revalidated. JSON decoding rejects unknown fields, trailing JSON and bodies exceeding 32 KiB. expected_revision fields are JSON preconditions; these handlers do not use If-Match. At least one of legacy_role or status is required.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string (uuid) | yes |  |
| `membership_id` | path | string (uuid) | yes |  |

Request body (required, `application/json`): [`BloemPlatformMembershipUpdate`](#bloemplatformmembershipupdate).

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemPlatformMembershipResponse`](#bloemplatformmembershipresponse) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: invalid JSON, unknown fields, trailing JSON or an administrative body exceeding 32 KiB. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the context is not platform-scoped or its account is no longer a platform administrator; organization_suspended: an organization context names a suspended organization or membership. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: an ID is malformed, or the organization or membership does not exist. |
| 409 | [`BloemNativeRevisionConflict`](#bloemnativerevisionconflict) | authorization_state_changed: expected_revision is not the membership's security_revision; current_revision carries the current value. membership_conflict: the owner's membership must stay an active admin. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed: expected_revision is not positive, neither legacy_role nor status is present, or a value is invalid. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `POST /api/bloem/v2/admin/platform/organizations/{id}/reactivate`

Reactivate an organization.

Operation ID: `reactivateBloemPlatformOrganization`.
Credentials: `bloemPlatformContext`.

Requires a current platform administrative context, except where the security alternatives explicitly admit a scoped API key. Originating login session and live platform authority are revalidated. JSON decoding rejects unknown fields, trailing JSON and bodies exceeding 32 KiB. expected_revision fields are JSON preconditions; these handlers do not use If-Match.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string (uuid) | yes |  |

Request body (required, `application/json`): [`BloemRevisionRequest`](#bloemrevisionrequest).

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemPlatformOrganizationResponse`](#bloemplatformorganizationresponse) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: invalid JSON, unknown fields, trailing JSON or an administrative body exceeding 32 KiB. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the context is not platform-scoped or its account is no longer a platform administrator; organization_suspended: an organization context names a suspended organization or membership. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: the organization ID is malformed or the organization does not exist. |
| 409 | [`BloemNativeRevisionConflict`](#bloemnativerevisionconflict) | authorization_state_changed: expected_revision is not the organization's policy_revision; current_revision carries the current value. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed: expected_revision is not positive. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `POST /api/bloem/v2/admin/platform/organizations/{id}/suspend`

Suspend an organization.

Operation ID: `suspendBloemPlatformOrganization`.
Credentials: `bloemPlatformContext`.

Requires a current platform administrative context, except where the security alternatives explicitly admit a scoped API key. Originating login session and live platform authority are revalidated. JSON decoding rejects unknown fields, trailing JSON and bodies exceeding 32 KiB. expected_revision fields are JSON preconditions; these handlers do not use If-Match.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string (uuid) | yes |  |

Request body (required, `application/json`): [`BloemRevisionRequest`](#bloemrevisionrequest).

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemPlatformOrganizationResponse`](#bloemplatformorganizationresponse) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: invalid JSON, unknown fields, trailing JSON or an administrative body exceeding 32 KiB. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the context is not platform-scoped or its account is no longer a platform administrator; organization_suspended: an organization context names a suspended organization or membership. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: the organization ID is malformed or the organization does not exist. |
| 409 | [`BloemNativeRevisionConflict`](#bloemnativerevisionconflict) | authorization_state_changed: expected_revision is not the organization's policy_revision; current_revision carries the current value. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed: expected_revision is not positive. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization or the administration store is unavailable. |

### `POST /api/bloem/v2/admin/platform/organizations/{id}/transfer-ownership`

Transfer ownership after explicit confirmation and reauthentication.

Operation ID: `transferBloemPlatformOrganizationOwnership`.
Credentials: `bloemPlatformContext`.

Requires a current platform administrative context, except where the security alternatives explicitly admit a scoped API key. Originating login session and live platform authority are revalidated. Field validation runs before the password check. The new owner must already be an active member and an enabled account. JSON decoding rejects unknown fields, trailing JSON and bodies exceeding 32 KiB. expected_revision fields are JSON preconditions; these handlers do not use If-Match.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string (uuid) | yes |  |

Request body (required, `application/json`): [`BloemPlatformOwnershipTransfer`](#bloemplatformownershiptransfer).

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemPlatformOrganizationResponse`](#bloemplatformorganizationresponse) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: invalid JSON, unknown fields, trailing JSON or an administrative body exceeding 32 KiB. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. reauthentication_required: password is missing or incorrect. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the context is not platform-scoped or its account is no longer a platform administrator; organization_suspended: an organization context names a suspended organization or membership. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: the organization ID is malformed, the organization does not exist, or the new owner has no membership in it. |
| 409 | [`BloemNativeRevisionConflict`](#bloemnativerevisionconflict) | authorization_state_changed: expected_revision is not the organization's policy_revision; current_revision carries the current value. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed: expected_revision or owner_account_id is not positive, confirmed is not true, or the new owner is not an enabled active member. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization, password verification or the administration store is unavailable. |

### `GET /api/bloem/v2/admin/platform/organizations/{organization_id}/accounts/{account_id}/entitlement`

Read authoritative account and profile entitlement policies.

Operation ID: `getBloemOrganizationAccountPolicy`.
Credentials: `bloemPlatformContext`; or `bloemEntitlementBulkKey`.

Requires a current platform administrative context, except where the security alternatives explicitly admit a scoped API key. Originating login session and live platform authority are revalidated. Also accepts a bearer API key owned by a currently enabled platform administrator. Unscoped keys are supported; scoped keys need the permission named by this security scheme. An organization context cannot broaden its authority.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `organization_id` | path | string (uuid) | yes |  |
| `account_id` | path | integer (int64) | yes |  |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`AccountPolicySnapshot`](#accountpolicysnapshot) | OK |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. With an API key, unauthorized: the key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the context is not platform-scoped or its account is no longer a platform administrator; organization_suspended: an organization context names a suspended organization or membership. With an API key, forbidden: the key's scopes do not permit this route; insufficient_platform_authority: its account is not an enabled platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: an ID is malformed or the account is not a member of the organization. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization is unavailable; entitlements_unavailable: entitlement administration is unavailable. With an API key, service_unavailable: the key could not be checked; retry after Retry-After. |

### `POST /api/bloem/v2/admin/platform/organizations/{organization_id}/entitlement-bulk/policy-jobs`

Enqueue a confirmed bulk entitlement policy job.

Operation ID: `createBloemPlatformOrganizationPolicyJob`.
Credentials: `bloemPlatformContext`; or `bloemEntitlementBulkKey`.

Requires a current platform administrative context, except where the security alternatives explicitly admit a scoped API key. Originating login session and live platform authority are revalidated. Also accepts a bearer API key owned by a currently enabled platform administrator. Unscoped keys are supported; scoped keys need the permission named by this security scheme. An organization context cannot broaden its authority. Direct paths resolve the active deployment default organization; organization paths require an active organization. Bulk request bodies have a 1 MiB limit. Selections and confirmations are immutable, expiring and actor-bound. An idempotency_key of 1 to 128 characters is required, in the body or the Idempotency-Key header. Repeating the command with the same key returns the original job; the same key with a different command returns 409 idempotency_conflict. A header key that differs from the body's returns 409 idempotency_key_conflict.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `organization_id` | path | string (uuid) | yes |  |
| `Idempotency-Key` | header | string |  | The command's idempotency_key, sent as a header. When the body also carries idempotency_key, the two must match. |

Request body (required, `application/json`): [`BloemPolicyBulkAction`](#bloempolicybulkaction).

| Status | Body | Meaning |
| --- | --- | --- |
| 201 | [`BloemPeopleJobResponse`](#bloempeoplejobresponse) | Created |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: invalid JSON, unknown fields, trailing JSON or body exceeding 1 MiB. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. With an API key, unauthorized: the key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the context is not platform-scoped or its account is no longer a platform administrator; organization_suspended: an organization context names a suspended organization or membership. With an API key, forbidden: the key's scopes do not permit this route; insufficient_platform_authority: its account is not an enabled platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: the organization is malformed, absent or not active; direct paths resolve the deployment default organization. The selection token may also be invalid, or the command's template or cohort absent. |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | idempotency_conflict: the idempotency_key was already used for a different command; policy_confirmation_stale: the preview changed or expired; selection_expired: the selection expired; authorization_state_changed: authorization changed since the preview. idempotency_key_conflict: the Idempotency-Key header differs from the body's idempotency_key. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed: idempotency_key is missing or longer than 128 characters, selection_token or confirmation_token is missing, or the command is invalid. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization is unavailable; entitlements_unavailable: entitlement administration is unavailable. With an API key, service_unavailable: the key could not be checked; retry after Retry-After. |

### `GET /api/bloem/v2/admin/platform/organizations/{organization_id}/entitlement-bulk/policy-jobs/{job_id}`

Read a bulk entitlement policy job.

Operation ID: `getBloemPlatformOrganizationPolicyJob`.
Credentials: `bloemPlatformContext`; or `bloemEntitlementBulkKey`.

Requires a current platform administrative context, except where the security alternatives explicitly admit a scoped API key. Originating login session and live platform authority are revalidated. Also accepts a bearer API key owned by a currently enabled platform administrator. Unscoped keys are supported; scoped keys need the permission named by this security scheme. An organization context cannot broaden its authority. Direct paths resolve the active deployment default organization; organization paths require an active organization. Bulk request bodies have a 1 MiB limit. Selections and confirmations are immutable, expiring and actor-bound.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `organization_id` | path | string (uuid) | yes |  |
| `job_id` | path | string | yes |  |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemPeopleJobResponse`](#bloempeoplejobresponse) | OK |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. With an API key, unauthorized: the key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the context is not platform-scoped or its account is no longer a platform administrator; organization_suspended: an organization context names a suspended organization or membership. With an API key, forbidden: the key's scopes do not permit this route; insufficient_platform_authority: its account is not an enabled platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: the organization is malformed, absent or not active; direct paths resolve the deployment default organization. The job may also be absent from the organization, longer than 128 characters or not a policy job. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization is unavailable; entitlements_unavailable: entitlement administration is unavailable. With an API key, service_unavailable: the key could not be checked; retry after Retry-After. |

### `POST /api/bloem/v2/admin/platform/organizations/{organization_id}/entitlement-bulk/policy-jobs/{job_id}/cancel`

Cancel an eligible bulk entitlement policy job.

Operation ID: `cancelBloemPlatformOrganizationPolicyJob`.
Credentials: `bloemPlatformContext`; or `bloemEntitlementBulkKey`.

Requires a current platform administrative context, except where the security alternatives explicitly admit a scoped API key. Originating login session and live platform authority are revalidated. Also accepts a bearer API key owned by a currently enabled platform administrator. Unscoped keys are supported; scoped keys need the permission named by this security scheme. An organization context cannot broaden its authority. Direct paths resolve the active deployment default organization; organization paths require an active organization. Bulk request bodies have a 1 MiB limit. Selections and confirmations are immutable, expiring and actor-bound. Send an empty JSON object; missing JSON is invalid. A completed, failed or cancelled job is returned unchanged.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `organization_id` | path | string (uuid) | yes |  |
| `job_id` | path | string | yes |  |

Request body (required, `application/json`): [`BloemJSONInputStruct {}Body`](#bloemjsoninputstruct-body).

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemPeopleJobResponse`](#bloempeoplejobresponse) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: invalid JSON, unknown fields, trailing JSON or body exceeding 1 MiB. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. With an API key, unauthorized: the key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the context is not platform-scoped or its account is no longer a platform administrator; organization_suspended: an organization context names a suspended organization or membership. With an API key, forbidden: the key's scopes do not permit this route; insufficient_platform_authority: its account is not an enabled platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: the organization is malformed, absent or not active; direct paths resolve the deployment default organization. The job may also be absent from the organization or longer than 128 characters. |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | job_not_cancellable: the job is not a policy job; authorization_state_changed: the actor's authority changed. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization is unavailable; entitlements_unavailable: entitlement administration is unavailable. With an API key, service_unavailable: the key could not be checked; retry after Retry-After. |

### `POST /api/bloem/v2/admin/platform/organizations/{organization_id}/entitlement-bulk/policy-previews`

Create a selection and preview a bulk policy command.

Operation ID: `previewBloemPlatformOrganizationPolicy`.
Credentials: `bloemPlatformContext`; or `bloemEntitlementBulkKey`.

Requires a current platform administrative context, except where the security alternatives explicitly admit a scoped API key. Originating login session and live platform authority are revalidated. Also accepts a bearer API key owned by a currently enabled platform administrator. Unscoped keys are supported; scoped keys need the permission named by this security scheme. An organization context cannot broaden its authority. Direct paths resolve the active deployment default organization; organization paths require an active organization. Bulk request bodies have a 1 MiB limit. Selections and confirmations are immutable, expiring and actor-bound.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `organization_id` | path | string (uuid) | yes |  |

Request body (required, `application/json`): [`BloemPlatformPolicyPreviewRequest`](#bloemplatformpolicypreviewrequest).

| Status | Body | Meaning |
| --- | --- | --- |
| 201 | [`BloemPlatformPolicyPreviewResponse`](#bloemplatformpolicypreviewresponse) | Created |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: invalid JSON, unknown fields, trailing JSON or body exceeding 1 MiB. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. With an API key, unauthorized: the key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the context is not platform-scoped or its account is no longer a platform administrator; organization_suspended: an organization context names a suspended organization or membership. With an API key, forbidden: the key's scopes do not permit this route; insufficient_platform_authority: its account is not an enabled platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: the organization is malformed, absent or not active; direct paths resolve the deployment default organization. Every account must be an active member, and the command's template or cohort must exist. |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | authorization_state_changed: the actor's authority changed during the preview; selection_expired: the selection expired before the preview completed. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed: account_ids is empty, has more than 10000 entries, or contains a non-positive or duplicate ID; or the command is invalid (fields.request). |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization is unavailable; entitlements_unavailable: entitlement administration is unavailable. With an API key, service_unavailable: the key could not be checked; retry after Retry-After. |

### `GET /api/bloem/v2/admin/platform/organizations/{organization_id}/entitlement-cohorts`

List organization entitlement cohorts.

Operation ID: `listBloemPlatformOrganizationEntitlementCohorts`.
Credentials: `bloemPlatformContext`; or `bloemEntitlementBulkKey`.

Requires a current platform administrative context, except where the security alternatives explicitly admit a scoped API key. Originating login session and live platform authority are revalidated. Also accepts a bearer API key owned by a currently enabled platform administrator. Unscoped keys are supported; scoped keys need the permission named by this security scheme. An organization context cannot broaden its authority.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `organization_id` | path | string (uuid) | yes |  |
| `include_archived` | query | boolean |  | true or false; defaults to false. Other query parameters return 422. |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemEntitlementCohortsResponse`](#bloementitlementcohortsresponse) | OK |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. With an API key, unauthorized: the key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the context is not platform-scoped or its account is no longer a platform administrator; organization_suspended: an organization context names a suspended organization or membership. With an API key, forbidden: the key's scopes do not permit this route; insufficient_platform_authority: its account is not an enabled platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: the organization is malformed, absent or not active; direct paths resolve the deployment default organization. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed: include_archived is not true or false, or another query parameter is present. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization is unavailable; entitlements_unavailable: entitlement administration is unavailable. With an API key, service_unavailable: the key could not be checked; retry after Retry-After. |

### `GET /api/bloem/v2/admin/platform/organizations/{organization_id}/entitlement-cohorts/{cohort_id}`

Read one organization entitlement cohort.

Operation ID: `getBloemPlatformOrganizationEntitlementCohort`.
Credentials: `bloemPlatformContext`; or `bloemEntitlementBulkKey`.

Requires a current platform administrative context, except where the security alternatives explicitly admit a scoped API key. Originating login session and live platform authority are revalidated. Also accepts a bearer API key owned by a currently enabled platform administrator. Unscoped keys are supported; scoped keys need the permission named by this security scheme. An organization context cannot broaden its authority.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `organization_id` | path | string (uuid) | yes |  |
| `cohort_id` | path | string (uuid) | yes |  |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemEntitlementCohortResponse`](#bloementitlementcohortresponse) | OK |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. With an API key, unauthorized: the key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the context is not platform-scoped or its account is no longer a platform administrator; organization_suspended: an organization context names a suspended organization or membership. With an API key, forbidden: the key's scopes do not permit this route; insufficient_platform_authority: its account is not an enabled platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: the organization is malformed, absent or not active; direct paths resolve the deployment default organization. The cohort may also be malformed or absent from the organization. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization is unavailable; entitlements_unavailable: entitlement administration is unavailable. With an API key, service_unavailable: the key could not be checked; retry after Retry-After. |

### `POST /api/bloem/v2/admin/platform/organizations/{organization_id}/entitlement-snapshots`

Read bounded account policy snapshots in one observation.

Operation ID: `readBloemOrganizationAccountPolicySnapshots`.
Credentials: `bloemPlatformContext`; or `bloemEntitlementBulkKey`.

Requires a current platform administrative context, except where the security alternatives explicitly admit a scoped API key. Originating login session and live platform authority are revalidated. Also accepts a bearer API key owned by a currently enabled platform administrator. Unscoped keys are supported; scoped keys need the permission named by this security scheme. An organization context cannot broaden its authority. Strict JSON body limit is 1 MiB; account_ids contains 1 to 10000 positive account IDs. Per-account failures use items[].error, not an HTTP failure.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `organization_id` | path | string (uuid) | yes |  |

Request body (required, `application/json`): [`BloemAccountPolicySnapshotsRequest`](#bloemaccountpolicysnapshotsrequest).

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemAccountPolicySnapshotsResponse`](#bloemaccountpolicysnapshotsresponse) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: invalid JSON, unknown fields, trailing JSON or body exceeding 1 MiB. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required: the bearer is not a valid administrative-context token; authorization_state_stale: its login session, account, membership or revisions changed. Exchange a new context through /admin/session. With an API key, unauthorized: the key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the context is not platform-scoped or its account is no longer a platform administrator; organization_suspended: an organization context names a suspended organization or membership. With an API key, forbidden: the key's scopes do not permit this route; insufficient_platform_authority: its account is not an enabled platform administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: the organization ID is malformed or nil. Accounts outside the organization are reported per item. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed: account_ids is empty, has more than 10000 entries or contains a non-positive ID. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization is unavailable; entitlements_unavailable: entitlement administration is unavailable. With an API key, service_unavailable: the key could not be checked; retry after Retry-After. |

### `GET /api/bloem/v2/admin/platform/tenants`

List reseller organizations with live usage.

Operation ID: `listBloemPlatformTenants`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. A bare JSON array. A tenant is an organization created through this API, with seats (limits.slots), shared video conversions (limits.transcodes) and frozen when suspended: frozen_reason is quota (more members than seats; lifts by itself) or admin (lifts only on thaw).

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | array of [`TenantResponse`](#tenantresponse) | OK |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `POST /api/bloem/v2/admin/platform/tenants`

Create a reseller organization.

Operation ID: `createBloemPlatformTenant`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. Idempotent on external_ref.service_id: a replay returns the same organization instead of creating a second. The plan, when named, is applied to the new organization.

Request body (required, `application/json`): [`BloemTenantCreateBody`](#bloemtenantcreatebody).

| Status | Body | Meaning |
| --- | --- | --- |
| 201 | [`TenantResponse`](#tenantresponse) | Created |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_json: the body is not valid JSON. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 422 | [`BloemNativeError`](README.md#bloemnativeerror) | validation: a tenant needs a name, an external service reference and at least one seat. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `GET /api/bloem/v2/admin/platform/tenants/{id}`

Read one reseller organization.

Operation ID: `getBloemPlatformTenant`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string | yes | The tenant's organization ID (UUID). A malformed or unknown ID is not_found. |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`TenantResponse`](#tenantresponse) | OK |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such tenant (a malformed ID answers the same). |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `DELETE /api/bloem/v2/admin/platform/tenants/{id}`

Retire a reseller organization.

Operation ID: `retireBloemPlatformTenant`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. The organization stays on record, suspended, with its external reference cleared. Its memberships are removed; member accounts with no other organization and no platform obligation are deleted.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string | yes | The tenant's organization ID (UUID). A malformed or unknown ID is not_found. |

| Status | Body | Meaning |
| --- | --- | --- |
| 204 |  | No Content |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such tenant (a malformed ID answers the same). |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: retirement is not available, or the credential could not be checked. |

### `GET /api/bloem/v2/admin/platform/tenants/{id}/branding`

Read an organization's branding.

Operation ID: `getBloemPlatformTenantBranding`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. Only the organization's own values: an empty field is Bloem's built-in default on its domains. assets maps each uploaded asset kind to its reference.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string | yes | The organization ID (UUID). A malformed or unknown ID is not_found. |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemOrganizationBranding`](#bloemorganizationbranding) | OK |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such organization (a malformed ID answers the same). |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | default_organization: the default organization uses the server's branding settings. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `PUT /api/bloem/v2/admin/platform/tenants/{id}/branding`

Change an organization's branding.

Operation ID: `updateBloemPlatformTenantBranding`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. Changes the fields it names; an empty string clears one.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string | yes | The organization ID (UUID). |

Request body (required, `application/json`): [`BloemOrganizationBrandingUpdate`](#bloemorganizationbrandingupdate).

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemOrganizationBranding`](#bloemorganizationbranding) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_json: the body is not valid JSON. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such organization (a malformed ID answers the same). |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | default_organization: the default organization uses the server's branding settings. |
| 422 | [`BloemNativeError`](README.md#bloemnativeerror) | validation: server_name is at most 80 characters and login_subtitle at most 200, without control characters; accent_color is a color such as #336699; default_theme a theme name such as dark. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `PUT /api/bloem/v2/admin/platform/tenants/{id}/branding/assets/{kind}`

Upload an organization's branding image.

Operation ID: `uploadBloemPlatformTenantBrandingAsset`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. The same limits and processing as the server's own branding upload. The image is shown on the organization's domains only.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string | yes | The organization ID (UUID). |
| `kind` | path | string: `wordmark`, `mark`, `favicon`, `login_bg` | yes | Branding asset slot |

Request body (required, `multipart/form-data`): [`AdminBrandingAssetForm`](#adminbrandingassetform).

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemOrganizationBrandingAssetResponse`](#bloemorganizationbrandingassetresponse) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: an unknown kind, a malformed form, or an unsupported image. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such organization (a malformed ID answers the same). |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | default_organization: the default organization uses the server's branding settings. |
| 413 | [`BloemNativeError`](README.md#bloemnativeerror) | too_large: the image exceeds the kind's limit. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | unavailable: asset storage is not configured. |

### `DELETE /api/bloem/v2/admin/platform/tenants/{id}/branding/assets/{kind}`

Remove an organization's branding image.

Operation ID: `deleteBloemPlatformTenantBrandingAsset`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string | yes | The organization ID (UUID). |
| `kind` | path | string: `wordmark`, `mark`, `favicon`, `login_bg` | yes | Branding asset slot |

| Status | Body | Meaning |
| --- | --- | --- |
| 204 |  | No Content |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: an unknown kind. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such organization (a malformed ID answers the same). |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | default_organization: the default organization uses the server's branding settings. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `GET /api/bloem/v2/admin/platform/tenants/{id}/domains`

List an organization's domains.

Operation ID: `listBloemPlatformTenantDomains`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. The primary domain comes first. A request on a registered domain shows its organization's branding, and that organization's emails link to its primary domain. A domain never decides what an account can reach.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string | yes | The organization ID (UUID). A malformed or unknown ID is not_found. |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemOrganizationDomainsResponse`](#bloemorganizationdomainsresponse) | OK |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such organization (a malformed ID answers the same). |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `POST /api/bloem/v2/admin/platform/tenants/{id}/domains`

Register a domain to an organization.

Operation ID: `addBloemPlatformTenantDomain`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. An organization's first domain is its primary; primary on a later one moves the primary to it. An administrator's unscoped API key records the domain as the storefront's (source garden), a Platform context as the platform administrator's.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string | yes | The organization ID (UUID). |

Request body (required, `application/json`): [`BloemOrganizationDomainRequest`](#bloemorganizationdomainrequest).

| Status | Body | Meaning |
| --- | --- | --- |
| 201 | [`BloemOrganizationDomainResponse`](#bloemorganizationdomainresponse) | Created |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_json: the body is not valid JSON. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such organization (a malformed ID answers the same). |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | domain_taken: the host is already registered. |
| 422 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_host: a host is a lower-case name with at least one dot, without scheme, port or path. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `DELETE /api/bloem/v2/admin/platform/tenants/{id}/domains/{host}`

Unregister a domain.

Operation ID: `removeBloemPlatformTenantDomain`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. Removing the primary makes the oldest remaining domain primary.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string | yes | The organization ID (UUID). |
| `host` | path | string | yes | A host registered to the organization, such as main.example.com. |

| Status | Body | Meaning |
| --- | --- | --- |
| 204 |  | No Content |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such organization, or it has no such domain. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `PUT /api/bloem/v2/admin/platform/tenants/{id}/domains/{host}/primary`

Make a domain the organization's primary.

Operation ID: `setBloemPlatformTenantPrimaryDomain`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string | yes | The organization ID (UUID). |
| `host` | path | string | yes | A host registered to the organization, such as main.example.com. |

| Status | Body | Meaning |
| --- | --- | --- |
| 204 |  | No Content |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such organization, or it has no such domain. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `POST /api/bloem/v2/admin/platform/tenants/{id}/freeze`

Suspend a reseller organization.

Operation ID: `freezeBloemPlatformTenant`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. Suspends with reason admin, for example for non-payment: members are refused new sessions and playback; data is kept.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string | yes | The tenant's organization ID (UUID). A malformed or unknown ID is not_found. |

| Status | Body | Meaning |
| --- | --- | --- |
| 204 |  | No Content |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such tenant (a malformed ID answers the same). |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `PATCH /api/bloem/v2/admin/platform/tenants/{id}/limits`

Change seats and shared conversions.

Operation ID: `updateBloemPlatformTenantLimits`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. Applied in place. Dropping seats below the members in use suspends the organization at once with reason quota, until members are removed.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string | yes | The tenant's organization ID (UUID). |

Request body (required, `application/json`): [`BloemTenantLimits`](#bloemtenantlimits).

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`TenantResponse`](#tenantresponse) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_json: the body is not valid JSON. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such tenant (a malformed ID answers the same). |
| 422 | [`BloemNativeError`](README.md#bloemnativeerror) | validation: slots must be at least 1 and transcodes 0 or more. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `POST /api/bloem/v2/admin/platform/tenants/{id}/thaw`

Lift an administrative suspension.

Operation ID: `thawBloemPlatformTenant`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. An organization still over its seats stays suspended, with reason quota.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `id` | path | string | yes | The tenant's organization ID (UUID). A malformed or unknown ID is not_found. |

| Status | Body | Meaning |
| --- | --- | --- |
| 204 |  | No Content |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such tenant (a malformed ID answers the same). |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `GET /api/bloem/v2/admin/platform/tenants/{tenant_id}/members`

List a reseller organization's members.

Operation ID: `listBloemPlatformTenantMembers`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. A bare JSON array. status is active, or suspended when the account is disabled.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `tenant_id` | path | string | yes | The tenant's organization ID (UUID). |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | array of [`TenantMemberResponse`](#tenantmemberresponse) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: the body is not valid JSON or the request is invalid. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such tenant, or the account is not a member of it (malformed IDs answer the same). |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | username_conflict: the username or email is already in use. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `POST /api/bloem/v2/admin/platform/tenants/{tenant_id}/members`

Add a member account to a reseller organization.

Operation ID: `createBloemPlatformTenantMember`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. Creates the account in the organization and takes one seat. A replay of the same Idempotency-Key and body returns the member with 200.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `tenant_id` | path | string | yes | The tenant's organization ID (UUID). |
| `Idempotency-Key` | header | string | yes | Required. A replay of the same key and body returns the member with 200; the same key for another body is idempotency_conflict. |

Request body (required, `application/json`): [`BloemTenantMemberCreateBody`](#bloemtenantmembercreatebody).

| Status | Body | Meaning |
| --- | --- | --- |
| 200 |  | The member, for a replay of the same key and body. |
| 201 | [`TenantMemberResponse`](#tenantmemberresponse) | Created |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: the body is not valid JSON, or the username, the email address or the password is invalid. A password the policy refuses is bad_request with code password_too_short, password_too_long, password_needs_uppercase or password_needs_special, the field-error codes Silo's v2 API gives it, and the message says the rule. idempotency_key_required: the Idempotency-Key header is missing. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such tenant, or the account is not a member of it (malformed IDs answer the same). |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | username_conflict: the username or email is already in use. idempotency_conflict: the key was used for a different command. |
| 422 | [`BloemNativeError`](README.md#bloemnativeerror) | slot_quota_exceeded: every seat is taken. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `GET /api/bloem/v2/admin/platform/tenants/{tenant_id}/members/{user_id}`

Read one member.

Operation ID: `getBloemPlatformTenantMember`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `tenant_id` | path | string | yes | The tenant's organization ID (UUID). |
| `user_id` | path | string | yes | The member's account ID. |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`TenantMemberResponse`](#tenantmemberresponse) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: the body is not valid JSON or the request is invalid. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such tenant, or the account is not a member of it (malformed IDs answer the same). |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | username_conflict: the username or email is already in use. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `PUT /api/bloem/v2/admin/platform/tenants/{tenant_id}/members/{user_id}`

Change a member's username or email.

Operation ID: `updateBloemPlatformTenantMember`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `tenant_id` | path | string | yes | The tenant's organization ID (UUID). |
| `user_id` | path | string | yes | The member's account ID. |

Request body (required, `application/json`): [`BloemTenantMemberUpdateBody`](#bloemtenantmemberupdatebody).

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`TenantMemberResponse`](#tenantmemberresponse) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: the body is not valid JSON or the request is invalid. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such tenant, or the account is not a member of it (malformed IDs answer the same). |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | username_conflict: the username or email is already in use. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `DELETE /api/bloem/v2/admin/platform/tenants/{tenant_id}/members/{user_id}`

Remove a member.

Operation ID: `deleteBloemPlatformTenantMember`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. Removes the membership and frees its seat; an account with no other organization is deleted.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `tenant_id` | path | string | yes | The tenant's organization ID (UUID). |
| `user_id` | path | string | yes | The member's account ID. |

| Status | Body | Meaning |
| --- | --- | --- |
| 204 |  | No Content |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: the body is not valid JSON or the request is invalid. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such tenant, or the account is not a member of it (malformed IDs answer the same). |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | username_conflict: the username or email is already in use. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `GET /api/bloem/v2/admin/platform/tenants/{tenant_id}/members/{user_id}/auth-sessions`

List a member's sign-in sessions.

Operation ID: `listBloemPlatformTenantMemberAuthSessions`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. Checks the membership, then serves the account's resource as the account routes do, limited to this organization's profiles.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `tenant_id` | path | string | yes | The tenant's organization ID (UUID). |
| `user_id` | path | string | yes | The member's account ID. |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | array of [`AdminUserAuthSessionResponse`](#adminuserauthsessionresponse) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: an invalid ID or body, a missing profile name, or an invalid max_playback_quality. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such tenant, or the account is not a member of it (malformed IDs answer the same). Also a profile, device or session the account does not have. |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | name_conflict: another profile has this name. primary_profile_protected: the account's main profile cannot be deleted. |
| 422 | [`BloemNativeError`](README.md#bloemnativeerror) | profile_limit_reached: the account's plan allows no more profiles. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `DELETE /api/bloem/v2/admin/platform/tenants/{tenant_id}/members/{user_id}/auth-sessions`

End every sign-in session of a member.

Operation ID: `revokeAllBloemPlatformTenantMemberAuthSessions`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. Checks the membership, then serves the account's resource as the account routes do, limited to this organization's profiles. Device sign-ins the account approved that no device has collected yet are withdrawn with them, so such a device cannot collect a session afterwards.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `tenant_id` | path | string | yes | The tenant's organization ID (UUID). |
| `user_id` | path | string | yes | The member's account ID. |

| Status | Body | Meaning |
| --- | --- | --- |
| 204 |  | No Content |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: an invalid ID or body, a missing profile name, or an invalid max_playback_quality. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such tenant, or the account is not a member of it (malformed IDs answer the same). Also a profile, device or session the account does not have. |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | name_conflict: another profile has this name. primary_profile_protected: the account's main profile cannot be deleted. |
| 422 | [`BloemNativeError`](README.md#bloemnativeerror) | profile_limit_reached: the account's plan allows no more profiles. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `DELETE /api/bloem/v2/admin/platform/tenants/{tenant_id}/members/{user_id}/auth-sessions/{session_id}`

End one of a member's sign-in sessions.

Operation ID: `revokeBloemPlatformTenantMemberAuthSession`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. Checks the membership, then serves the account's resource as the account routes do, limited to this organization's profiles.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `tenant_id` | path | string | yes | The tenant's organization ID (UUID). |
| `user_id` | path | string | yes | The member's account ID. |
| `session_id` | path | string | yes |  |

| Status | Body | Meaning |
| --- | --- | --- |
| 204 |  | No Content |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: an invalid ID or body, a missing profile name, or an invalid max_playback_quality. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such tenant, or the account is not a member of it (malformed IDs answer the same). Also a profile, device or session the account does not have. |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | name_conflict: another profile has this name. primary_profile_protected: the account's main profile cannot be deleted. |
| 422 | [`BloemNativeError`](README.md#bloemnativeerror) | profile_limit_reached: the account's plan allows no more profiles. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `GET /api/bloem/v2/admin/platform/tenants/{tenant_id}/members/{user_id}/devices`

List a member's devices.

Operation ID: `listBloemPlatformTenantMemberDevices`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. Checks the membership, then serves the account's resource as the account routes do, limited to this organization's profiles.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `tenant_id` | path | string | yes | The tenant's organization ID (UUID). |
| `user_id` | path | string | yes | The member's account ID. |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | array of [`AdminUserDevice`](#adminuserdevice) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: an invalid ID or body, a missing profile name, or an invalid max_playback_quality. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such tenant, or the account is not a member of it (malformed IDs answer the same). Also a profile, device or session the account does not have. |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | name_conflict: another profile has this name. primary_profile_protected: the account's main profile cannot be deleted. |
| 422 | [`BloemNativeError`](README.md#bloemnativeerror) | profile_limit_reached: the account's plan allows no more profiles. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `DELETE /api/bloem/v2/admin/platform/tenants/{tenant_id}/members/{user_id}/devices/{device_id}`

Remove a member's device.

Operation ID: `deleteBloemPlatformTenantMemberDevice`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. Checks the membership, then serves the account's resource as the account routes do, limited to this organization's profiles.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `tenant_id` | path | string | yes | The tenant's organization ID (UUID). |
| `user_id` | path | string | yes | The member's account ID. |
| `device_id` | path | string | yes |  |

| Status | Body | Meaning |
| --- | --- | --- |
| 204 |  | No Content |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: an invalid ID or body, a missing profile name, or an invalid max_playback_quality. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such tenant, or the account is not a member of it (malformed IDs answer the same). Also a profile, device or session the account does not have. |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | name_conflict: another profile has this name. primary_profile_protected: the account's main profile cannot be deleted. |
| 422 | [`BloemNativeError`](README.md#bloemnativeerror) | profile_limit_reached: the account's plan allows no more profiles. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `GET /api/bloem/v2/admin/platform/tenants/{tenant_id}/members/{user_id}/profiles`

List a member's profiles.

Operation ID: `listBloemPlatformTenantMemberProfiles`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. Checks the membership, then serves the account's resource as the account routes do, limited to this organization's profiles.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `tenant_id` | path | string | yes | The tenant's organization ID (UUID). |
| `user_id` | path | string | yes | The member's account ID. |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | array of [`ProfileView`](#profileview) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: an invalid ID or body, a missing profile name, or an invalid max_playback_quality. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such tenant, or the account is not a member of it (malformed IDs answer the same). Also a profile, device or session the account does not have. |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | name_conflict: another profile has this name. primary_profile_protected: the account's main profile cannot be deleted. |
| 422 | [`BloemNativeError`](README.md#bloemnativeerror) | profile_limit_reached: the account's plan allows no more profiles. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `POST /api/bloem/v2/admin/platform/tenants/{tenant_id}/members/{user_id}/profiles`

Create a profile for a member.

Operation ID: `createBloemPlatformTenantMemberProfile`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. Checks the membership, then serves the account's resource as the account routes do, limited to this organization's profiles.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `tenant_id` | path | string | yes | The tenant's organization ID (UUID). |
| `user_id` | path | string | yes | The member's account ID. |

Request body (required, `application/json`): [`ProfileCreateRequest`](#profilecreaterequest).

| Status | Body | Meaning |
| --- | --- | --- |
| 201 | [`ProfileView`](#profileview) | Created |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: an invalid ID or body, a missing profile name, or an invalid max_playback_quality. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such tenant, or the account is not a member of it (malformed IDs answer the same). Also a profile, device or session the account does not have. |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | name_conflict: another profile has this name. primary_profile_protected: the account's main profile cannot be deleted. |
| 422 | [`BloemNativeError`](README.md#bloemnativeerror) | profile_limit_reached: the account's plan allows no more profiles. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `PUT /api/bloem/v2/admin/platform/tenants/{tenant_id}/members/{user_id}/profiles/{profile_id}`

Change a member's profile.

Operation ID: `updateBloemPlatformTenantMemberProfile`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. Checks the membership, then serves the account's resource as the account routes do, limited to this organization's profiles.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `tenant_id` | path | string | yes | The tenant's organization ID (UUID). |
| `user_id` | path | string | yes | The member's account ID. |
| `profile_id` | path | string | yes |  |

Request body (required, `application/json`): [`ProfileUpdateRequest`](#profileupdaterequest).

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`ProfileView`](#profileview) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: an invalid ID or body, a missing profile name, or an invalid max_playback_quality. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such tenant, or the account is not a member of it (malformed IDs answer the same). Also a profile, device or session the account does not have. |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | name_conflict: another profile has this name. primary_profile_protected: the account's main profile cannot be deleted. |
| 422 | [`BloemNativeError`](README.md#bloemnativeerror) | profile_limit_reached: the account's plan allows no more profiles. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `DELETE /api/bloem/v2/admin/platform/tenants/{tenant_id}/members/{user_id}/profiles/{profile_id}`

Delete a member's profile.

Operation ID: `deleteBloemPlatformTenantMemberProfile`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. Checks the membership, then serves the account's resource as the account routes do, limited to this organization's profiles.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `tenant_id` | path | string | yes | The tenant's organization ID (UUID). |
| `user_id` | path | string | yes | The member's account ID. |
| `profile_id` | path | string | yes |  |

| Status | Body | Meaning |
| --- | --- | --- |
| 204 |  | No Content |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: an invalid ID or body, a missing profile name, or an invalid max_playback_quality. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such tenant, or the account is not a member of it (malformed IDs answer the same). Also a profile, device or session the account does not have. |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | name_conflict: another profile has this name. primary_profile_protected: the account's main profile cannot be deleted. |
| 422 | [`BloemNativeError`](README.md#bloemnativeerror) | profile_limit_reached: the account's plan allows no more profiles. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `POST /api/bloem/v2/admin/platform/tenants/{tenant_id}/members/{user_id}/reset-password`

Set a member's password.

Operation ID: `resetBloemPlatformTenantMemberPassword`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. The new password passes the server's password policy, and the account's sign-in sessions end. Device sign-ins the account approved that no device has collected yet are withdrawn with them, so such a device cannot collect a session afterwards.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `tenant_id` | path | string | yes | The tenant's organization ID (UUID). |
| `user_id` | path | string | yes | The member's account ID. |

Request body (required, `application/json`): [`BloemTenantMemberPasswordBody`](#bloemtenantmemberpasswordbody).

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`TenantMemberResponse`](#tenantmemberresponse) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: the body is not valid JSON or the password is missing. A password the policy refuses is bad_request with code password_too_short, password_too_long, password_needs_uppercase or password_needs_special, the field-error codes Silo's v2 API gives it, and the message says the rule. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such tenant, or the account is not a member of it (malformed IDs answer the same). |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | username_conflict: the username or email is already in use. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `POST /api/bloem/v2/admin/platform/tenants/{tenant_id}/members/{user_id}/resume`

Resume a suspended member's account.

Operation ID: `resumeBloemPlatformTenantMember`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `tenant_id` | path | string | yes | The tenant's organization ID (UUID). |
| `user_id` | path | string | yes | The member's account ID. |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`TenantMemberResponse`](#tenantmemberresponse) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: the body is not valid JSON or the request is invalid. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such tenant, or the account is not a member of it (malformed IDs answer the same). |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | username_conflict: the username or email is already in use. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `POST /api/bloem/v2/admin/platform/tenants/{tenant_id}/members/{user_id}/suspend`

Suspend a member's account.

Operation ID: `suspendBloemPlatformTenantMember`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys, organization contexts and account sessions are refused, and the account is checked again on every request. The account is disabled and its sign-in sessions end. Device sign-ins the account approved that no device has collected yet are withdrawn with them, so such a device cannot collect a session afterwards. Resuming the member does not bring them back.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `tenant_id` | path | string | yes | The tenant's organization ID (UUID). |
| `user_id` | path | string | yes | The member's account ID. |

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`TenantMemberResponse`](#tenantmemberresponse) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | bad_request: the body is not valid JSON or the request is invalid. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key, or the account is no longer an enabled administrator. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: no such tenant, or the account is not a member of it (malformed IDs answer the same). |
| 409 | [`BloemNativeError`](README.md#bloemnativeerror) | username_conflict: the username or email is already in use. |
| 500 | [`BloemNativeError`](README.md#bloemnativeerror) | internal_error: the operation failed; details are withheld. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable or service_unavailable: the credential or the account could not be checked. |

### `GET /api/bloem/v2/admin/search/mirror`

Read the search mirror's status.

Operation ID: `getBloemSearchMirrorStatus`.
Credentials: `bloemPlatformContext`; or `bearerAuth`.

Requires a Platform administrative context or an enabled administrator's unscoped API key; scoped keys and organization contexts are refused. The search mirror is an optional second Meilisearch that holds a copy of the catalog index, switched on by SILO_MEILISEARCH_MIRROR_URL. Reports whether this server has it configured (its address without any password, and where its key comes from, never the key), its state (off, following, copying, waiting, unreachable, needs_full_copy, misconfigured, failing or settling), how far behind it is, the rows waiting, the published index next to the main index, the last full copy, the last error, the dead-letter count and the lag cap. state_exists is true when this database holds mirror state even though this server has no mirror configured; warnings then carries configured_on_one_copy_only. The route is read-only. Responses are not cacheable.

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`SearchMirrorStatus`](#searchmirrorstatus) | OK |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_session_required or authorization_state_stale: the administrative context is missing, invalid or no longer current; unauthorized: the API key is invalid or its account is disabled. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: the credential is neither a Platform context nor an administrator's unscoped API key; forbidden: the API key's scopes exclude this route. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | search_mirror_status_unavailable: the database is unavailable; tenant_unavailable or service_unavailable: the credential could not be checked. |

### `POST /api/bloem/v2/admin/session`

Exchange a login session for a scoped administrative context.

Operation ID: `createBloemAdminSession`.
Credentials: `bloemAdminLoginSession`.

Requires an authenticated account with a current login-session ID and account incarnation. API keys without a login session are refused. scope=platform forbids organization_id and requires current platform authority. scope=organization requires organization_id and current organization administrator or platform authority; membership and organization must be active. The new token is bound to the originating login session. Strict JSON; body limit 16 KiB. Break-glass: for scope=organization, a caller with no membership who is the server Owner may send support.reason (10 to 500 characters) to open the organization. Every opening is recorded, capped at four hours, and shown to the organization's administrators in Activity with its reason. The pass then has authority platform_admin, no membership, access_basis support and the support_access_id; it works on organization routes only. Renew it with support.access_id while the same login session and access are still open. A suspended organization stays 403 organization_suspended. The request must act as the account's primary profile: X-Profile-Id names it, with an X-Profile-Token bound to this login session when it has a PIN. A request without X-Profile-Id is accepted only while no profile on the account has a PIN or a limit.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `X-Profile-Id` | header | string |  | The account's primary profile. Optional only while no profile on the account has a PIN or a limit. |
| `X-Profile-Token` | header | string |  | The primary profile's PIN verification token for this login session; required when that profile has a PIN. |

Request body (required, `application/json`): [`BloemAdminSessionRequest`](#bloemadminsessionrequest).

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemAdminSessionResponse`](#bloemadminsessionresponse) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: invalid scope, JSON, organization selection or body exceeding 16 KiB. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | unauthorized: authentication is missing or invalid, the account identity is incomplete, or the credential has no login session (API keys cannot exchange); authorization_state_stale: the membership or its revisions changed during the exchange. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | insufficient_platform_authority: scope=platform without current platform authority; insufficient_organization_authority: the membership is not an organization administrator; organization_suspended: the organization or membership is suspended; forbidden: the request does not act as the account's primary profile, or this session cannot use the route; profile_unverified: the primary profile has a PIN and X-Profile-Token is missing or invalid for this login session; password_change_required: this session cannot use the route. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: the selected organization is absent, hidden or still initializing, or this account has no membership in it or only an invitation; also the answer to a support request from any caller who may not open it, or whose access_id is not an open access of this login session. |
| 422 | [`BloemNativeValidationError`](#bloemnativevalidationerror) | validation_failed (fields support.reason): the server Owner opens an active organization without a reason of 10 to 500 characters without control characters. |
| 429 | [`BloemNativeError`](README.md#bloemnativeerror) | rate_limited: the operator opened 20 support accesses in the last hour; Retry-After says when to retry. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | tenant_unavailable: administrative authorization is unavailable; service_unavailable: the login session could not be checked, retry after Retry-After. |

### `DELETE /api/bloem/v2/admin/session`

Clear the caller's administrative context session cookie.

Operation ID: `deleteBloemAdminSession`.
Credentials: `bloemAdminLoginSession`.

Clears the bloem_admin_session cookie with Cache-Control: no-store. Rejects impersonated and remote-playback sessions.

| Status | Body | Meaning |
| --- | --- | --- |
| 204 |  | No Content |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | Authentication or a current session of the required token type is missing; administrative routes require an administrative-context token. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | impersonation_forbidden or session_purpose_forbidden. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | The feature or its authority dependencies are unavailable. |

### `POST /api/bloem/v2/admin/session/refresh`

Refresh an active scoped administrative context token.

Operation ID: `refreshBloemAdminSession`.
Credentials: `bloemAdminLoginSession`.

Revalidates the active login session, membership, organization status, and live authority, then issues a fresh domain-separated administrative context token. The request must act as the account's primary profile: X-Profile-Id names it, with an X-Profile-Token bound to this login session when it has a PIN. A request without X-Profile-Id is accepted only while no profile on the account has a PIN or a limit.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `X-Profile-Id` | header | string |  | The account's primary profile. Optional only while no profile on the account has a PIN or a limit. |
| `X-Profile-Token` | header | string |  | The primary profile's PIN verification token for this login session; required when that profile has a PIN. |

Request body (required, `application/json`): [`BloemAdminSessionRequest`](#bloemadminsessionrequest).

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemAdminSessionResponse`](#bloemadminsessionresponse) | OK |
| 400 | [`BloemNativeError`](README.md#bloemnativeerror) | invalid_request: scope or organization_id could not be resolved. |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | Authentication or a current session of the required token type is missing; administrative routes require an administrative-context token. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | impersonation_forbidden, session_purpose_forbidden, organization_suspended, or insufficient authority; forbidden: the request does not act as the account's primary profile; profile_unverified: the primary profile has a PIN and X-Profile-Token is missing or invalid for this login session. |
| 404 | [`BloemNativeError`](README.md#bloemnativeerror) | not_found: the target organization or support access is unavailable. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | The feature or its authority dependencies are unavailable. |

### `GET /api/bloem/v2/organization/live/ws`

Open the organization live socket with a ticket.

Operation ID: `connectBloemOrganizationLiveSocket`.
Credentials: `bloemOrganizationLiveTicket`.

WebSocket upgrade, protocol bloem-live.v1. The path is outside /admin because a WebSocket client cannot send an Authorization header; the ticket in Sec-WebSocket-Protocol is the credential, and the context it carries is revalidated as the ticket route does. Client frames (JSON text, at most 4 KiB): {"op":"subscribe","channels":[...],"resume":null} and {"op":"unsubscribe","channels":[...]}. Channels: org.streams, org.people, org.activity. Server frames: {"op":"change","seq","channel","id","rev","kind"} with kind created, updated or deleted; {"op":"heartbeat","seq"} every 25 seconds; {"op":"resync","seq","channel"}, sent after every subscribe and whenever signals may have been lost; {"op":"error","code","channel"} with code unknown_channel, unavailable or too_many_channels. A change names an item and a revision, never its content: re-read it through the matching REST route. Close codes: 4401 invalid ticket, 4403 the context no longer holds, 4408 the context or the one-hour limit ended (renew and reconnect), 4429 more than 5 sockets for the account and organization on this server, 1012 server restart, 1013 try again later, 1008 a frame this protocol does not accept, 1009 a frame over 4 KiB. Full contract: docs/design/bloem-org-live.md.

| Parameter | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `Sec-WebSocket-Protocol` | header | string | yes | bloem-live.v1, ticket.<single-use-ticket>. |
| `Origin` | header | string |  | Absent, an app scheme or null, or a browser origin that matches the server's public origin. |

| Status | Body | Meaning |
| --- | --- | --- |
| 101 |  | Switching protocols. The ticket is checked after the upgrade: a bad, used, expired or foreign ticket closes the socket with 4401. |
| 400 | `text/plain` string | Plain text: not a valid handshake (a ticket or token in the URL, a body, a missing or wrong subprotocol, a malformed upgrade). |
| 403 | `text/plain` string | Plain text: the browser origin is not allowed. |
| 503 | `text/plain` string | Plain text: live updates are unavailable on this server, or its change feed is down (Retry-After: 5). |

### `GET /api/bloem/v2/organizations`

The organizations this account belongs to.

Operation ID: `listBloemOrganizations`.
Credentials: `bearerAuth`.

Requires an account bearer token or API key; no profile or organization needs to be selected. Lists only active memberships in active organizations that have an owner.

| Status | Body | Meaning |
| --- | --- | --- |
| 200 | [`BloemOrganizationsOutputBody`](#bloemorganizationsoutputbody) | OK |
| 401 | [`BloemNativeError`](README.md#bloemnativeerror) | unauthorized: the bearer credential is missing, invalid or expired, its login session ended, or the account's role changed since the token was issued. |
| 403 | [`BloemNativeError`](README.md#bloemnativeerror) | forbidden: API key scopes, a preview session, a remote-playback binding or a device binding does not permit this request. password_change_required: the session must replace its temporary password first. |
| 503 | [`BloemNativeError`](README.md#bloemnativeerror) | service_unavailable: the credential could not be checked; retry after Retry-After. tenant_unavailable: memberships or organizations could not be read, or tenant authorization is not configured. |

## Schemas

### AccountPolicySnapshot

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `account_id` | integer (int64) | yes |  |
| `cohort_id` | string |  |  |
| `cohort_revision` | integer (int64) |  |  |
| `group_id` | integer (int64) | yes |  |
| `observed_at` | string (date-time) | yes |  |
| `organization_id` | string | yes |  |
| `policy` | [`EffectivePolicySnapshot`](#effectivepolicysnapshot) | yes |  |
| `policy_revision` | integer (int64) | yes |  |
| `profiles` | array of [`ProfilePolicySnapshot`](#profilepolicysnapshot) | yes |  |
| `source_template_key` | string |  |  |
| `source_template_revision` | integer (int64) |  |  |
| `state` | string | yes |  |

### AccountPolicySnapshotResult

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `account_id` | integer (int64) | yes |  |
| `error` | string |  |  |
| `snapshot` | [`AccountPolicySnapshot`](#accountpolicysnapshot) |  |  |

### AdminAccessGroup

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `allowed_permissions` | array of string or null | yes |  |
| `audio_transcode_allowed` | boolean | yes |  |
| `created_at` | string (date-time) | yes | RFC 3339 instant in UTC with millisecond precision |
| `description` | string | yes |  |
| `download_allowed` | boolean | yes |  |
| `download_transcode_allowed` | boolean | yes |  |
| `id` | string | yes | Opaque identifier |
| `is_default` | boolean | yes |  |
| `library_ids` | array of string or null | yes |  |
| `max_local_stream_bitrate_kbps` | integer (int64) | yes | Local per-stream bitrate ceiling in kbps; 0 means unlimited |
| `max_playback_quality` | string | yes |  |
| `max_profiles` | integer (int64) | yes | Household profiles each member account may have, unless the account overrides it |
| `max_remote_stream_bitrate_kbps` | integer (int64) | yes | Remote per-stream bitrate ceiling in kbps; 0 means unlimited |
| `max_streams` | integer (int64) | yes |  |
| `max_transcodes` | integer (int64) | yes |  |
| `name` | string | yes |  |
| `requests_allowed` | boolean | yes |  |
| `transcode_allowed` | boolean | yes |  |
| `updated_at` | string (date-time) | yes | RFC 3339 instant in UTC with millisecond precision |

### AdminBrandingAssetForm

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `file` | string (binary) | yes | The image: PNG, JPEG or WebP for every kind; favicon also accepts ICO and SVG. Per-kind caps: 8 MiB (wordmark, mark), 1 MiB (favicon), 12 MiB (login_bg). |

### AdminGroupRef

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `id` | integer (int64) |  |  |
| `name` | string |  |  |

### AdminInvitation

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `accepted_at` | string (date-time) |  | RFC 3339 instant in UTC with millisecond precision |
| `accepted_user_id` | string |  | Opaque identifier |
| `access_group_id` | string |  | Opaque identifier |
| `create_profile` | boolean | yes |  |
| `created_at` | string (date-time) | yes | RFC 3339 instant in UTC with millisecond precision |
| `delivery` | string: `link`, `email_sent`, `email_unconfirmed`, `unknown` | yes | How the link reached the invitee. email_unconfirmed: the send failed or its outcome is uncertain. unknown: created before delivery was recorded. |
| `email` | string | yes | The bound address. Empty for a pending invitation created with delivery=link; after its acceptance, the address the account took. |
| `expires_at` | string (date-time) | yes | RFC 3339 instant in UTC with millisecond precision |
| `id` | string | yes | Opaque identifier |
| `invited_by` | string | yes | Opaque identifier |
| `invited_by_name` | string | yes |  |
| `library_ids` | array of string or null | yes | Null inherits library access; an empty array is an explicit empty override. |
| `note` | string | yes |  |
| `role` | string: `user`, `admin` | yes |  |
| `show_tour` | boolean | yes |  |
| `status` | string: `pending`, `accepted`, `revoked`, `expired` | yes |  |

### AdminOrganizationRef

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `id` | string | yes |  |
| `membership_id` | string |  |  |

### AdminSubjectRef

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `account_id` | integer (int64) |  |  |
| `profile_id` | string |  |  |

### AdminUserAuthSessionResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `auth_method` | string |  |  |
| `created_at` | string (date-time) | yes |  |
| `device_id` | string |  |  |
| `device_name` | string |  |  |
| `expires_at` | string (date-time) | yes |  |
| `id` | string | yes |  |
| `ip_address` | string |  |  |
| `is_impersonation_session` | boolean | yes |  |
| `revoked_at` | string (date-time) |  |  |

### AdminUserDevice

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `device_id` | string | yes |  |
| `device_name` | string | yes |  |
| `device_platform` | string | yes |  |
| `last_seen_at` | string or null (date-time) | yes | Latest registration by the app; null when the device is known only from saved settings |
| `last_updated` | string or null (date-time) | yes | Latest of registration and saved-setting writes |
| `override_count` | integer (int64) | yes | Saved per-device settings across profiles |
| `profiles` | array of [`AdminUserDeviceProfile`](#adminuserdeviceprofile) | yes |  |

### AdminUserDeviceProfile

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `last_seen_at` | string or null (date-time) | yes | RFC 3339 instant in UTC with millisecond precision, or null |
| `override_count` | integer (int64) | yes |  |
| `profile_id` | string | yes | Opaque identifier |
| `profile_name` | string | yes | Empty when the profile no longer exists |

### AdminUserView

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `access_group_id` | integer or null (int64) | yes |  |
| `applied_entitlement_revision` | integer (int64) |  |  |
| `audio_transcode_allowed` | boolean or null | yes |  |
| `created_at` | string (date-time) | yes |  |
| `download_allowed` | boolean or null | yes |  |
| `download_transcode_allowed` | boolean or null | yes |  |
| `effective_policy` | [`EffectivePolicyView`](#effectivepolicyview) | yes |  |
| `email` | string | yes |  |
| `enabled` | boolean | yes |  |
| `id` | integer (int64) | yes |  |
| `last_active_at` | string (date-time) |  |  |
| `library_ids` | array of integer (int64) | yes |  |
| `max_playback_quality` | string or null | yes |  |
| `max_profiles` | integer (int64) | yes |  |
| `max_streams` | integer or null (int64) | yes |  |
| `max_transcodes` | integer or null (int64) | yes |  |
| `permissions` | array of string | yes |  |
| `requests_allowed` | boolean or null | yes |  |
| `role` | string | yes |  |
| `transcode_allowed` | boolean or null | yes |  |
| `updated_at` | string (date-time) | yes |  |
| `username` | string | yes |  |

### AuditEvent

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `action` | string | yes |  |
| `actor_account_id` | integer (int64) |  |  |
| `created_at` | string (date-time) | yes |  |
| `id` | integer (int64) | yes |  |
| `organization_id` | string |  |  |
| `request_id` | string |  |  |
| `target_account_id` | integer (int64) |  |  |
| `template_key` | string |  |  |
| `template_revision` | integer (int64) |  |  |

### BloemAccountPolicySnapshotsRequest

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `account_ids` | array of integer (int64) | yes |  |

### BloemAccountPolicySnapshotsResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `items` | array of [`AccountPolicySnapshotResult`](#accountpolicysnapshotresult) | yes |  |
| `observed_at` | string (date-time) | yes |  |

### BloemAdminContextSummary

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `access_basis` | string: `membership`, `support` |  | membership: the caller is a member of the organization. support: the pass was opened under break-glass access and carries no membership. |
| `authority` | string | yes |  |
| `key` | string | yes |  |
| `membership_id` | string |  |  |
| `name` | string | yes |  |
| `organization_id` | string |  |  |
| `policy_revision` | integer (int64) |  |  |
| `scope` | string | yes |  |
| `security_revision` | integer (int64) |  |  |
| `status` | string | yes |  |
| `support_access_id` | string (uuid) |  |  |
| `support_expires_at` | string (date-time) |  | When the access ends, at most four hours after it was opened. A re-mint cannot extend it. |

### BloemAdminSessionRequest

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `organization_id` | string |  |  |
| `scope` | string: `platform`, `organization` | yes |  |
| `support` | [`BloemAdminSessionSupport`](#bloemadminsessionsupport) |  | Break-glass access to an organization the caller is not a member of. Ignored when the caller has an active membership there. Only the server Owner may use it; for every other caller the answer is the 404 they always got. |

### BloemAdminSessionResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `access_token` | string | yes |  |
| `context` | [`BloemAdminContextSummary`](#bloemadmincontextsummary) | yes |  |
| `expires_at` | string (date-time) | yes |  |

### BloemAdminSessionSupport

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `access_id` | string (uuid) |  | The support_access_id of an access this login session opened and that is still open. The access never lasts longer than four hours from opening. |
| `reason` | string |  | Why the organization is being opened, shown to its administrators in Activity. Required to open; send access_id instead to renew. |

### BloemAdultOrgEntitlementRequest

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `enabled` | boolean or null | yes |  |

### BloemAdultOrgEntitlementResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `enabled` | boolean | yes |  |
| `organization_id` | string | yes |  |
| `updated_at` | string (date-time) |  |  |
| `updated_by_user_id` | integer (int64) |  |  |

### BloemEntitlementApplyRequest

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `confirmation_token` | string |  |  |
| `dry_run_token` | string |  |  |
| `idempotency_key` | string |  |  |
| `template_key` | string | yes |  |
| `template_revision` | integer (int64) | yes |  |

### BloemEntitlementApplyResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `account_id` | integer (int64) |  |  |
| `changed` | boolean | yes |  |
| `dry_run` | boolean | yes |  |
| `group_id` | integer (int64) |  |  |
| `organization_id` | string | yes |  |
| `policy` | [`BloemEntitlementPolicy`](#bloementitlementpolicy) | yes |  |
| `previous_template_key` | string |  |  |
| `previous_template_revision` | integer (int64) |  |  |
| `profiles_moved` | integer (int64) |  |  |
| `template_key` | string | yes |  |
| `template_revision` | integer (int64) | yes |  |

### BloemEntitlementAuditResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `events` | array of [`AuditEvent`](#auditevent) | yes |  |

### BloemEntitlementCohort

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `access_group_id` | integer (int64) | yes |  |
| `archived` | boolean | yes |  |
| `cohort_id` | string | yes |  |
| `created_at` | string (date-time) | yes |  |
| `created_by_account_id` | integer (int64) |  |  |
| `derivation_kind` | string | yes |  |
| `member_count` | integer (int64) | yes |  |
| `name` | string | yes |  |
| `organization_id` | string | yes |  |
| `parent_cohort_id` | string |  |  |
| `policy` | [`PolicyView`](#policyview) | yes |  |
| `policy_digest` | string | yes |  |
| `revision` | integer (int64) | yes |  |
| `source_template_key` | string |  |  |
| `source_template_revision` | integer (int64) |  |  |

### BloemEntitlementCohortResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `cohort` | [`BloemEntitlementCohort`](#bloementitlementcohort) | yes |  |

### BloemEntitlementCohortsResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `cohorts` | array of [`BloemEntitlementCohort`](#bloementitlementcohort) | yes |  |

### BloemEntitlementDryRunChange

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `after` | [`BloemEntitlementDryRunChangeAfterStruct`](#bloementitlementdryrunchangeafterstruct) | yes |  |
| `before` | [`BloemEntitlementDryRunChangeBeforeStruct`](#bloementitlementdryrunchangebeforestruct) | yes |  |
| `field` | string | yes |  |

### BloemEntitlementDryRunChangeAfterStruct

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `template_key` | string | yes |  |
| `template_revision` | integer (int64) | yes |  |

### BloemEntitlementDryRunChangeBeforeStruct

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `template_key` | string | yes |  |
| `template_revision` | integer (int64) | yes |  |

### BloemEntitlementDryRunResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `changed` | boolean | yes |  |
| `changes` | array of [`BloemEntitlementDryRunChange`](#bloementitlementdryrunchange) | yes |  |
| `confirmation_token` | string | yes |  |
| `dry_run_token` | string | yes |  |
| `expires_at` | string (date-time) | yes |  |
| `result` | [`BloemEntitlementApplyResponse`](#bloementitlementapplyresponse) | yes |  |
| `template_key` | string | yes |  |
| `template_revision` | integer (int64) | yes |  |
| `warnings` | array of string | yes |  |

### BloemEntitlementManagedGroup

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `id` | integer (int64) | yes |  |
| `name` | string | yes |  |
| `policy` | [`BloemEntitlementPolicy`](#bloementitlementpolicy) | yes |  |

### BloemEntitlementPolicy

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `all_libraries` | boolean | yes |  |
| `allowed_permissions` | array of string or null | yes |  |
| `download_allowed` | boolean | yes |  |
| `download_transcode_allowed` | boolean | yes |  |
| `library_ids` | array of integer (int64) or null | yes |  |
| `max_playback_quality` | string | yes |  |
| `max_profiles` | integer (int64) | yes |  |
| `max_streams` | integer (int64) | yes |  |
| `max_transcodes` | integer (int64) | yes |  |
| `playback_allowed` | boolean | yes |  |
| `requests_allowed` | boolean | yes |  |
| `transcode_allowed` | boolean | yes |  |

### BloemHouseholdLoginCapRequest

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `max_logins` | integer or null (int64) | yes | The most household logins the main account may have, made fresh or from a profile; 0 allows none. |

### BloemHouseholdLoginCapView

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `account_id` | integer (int64) | yes | The main account. |
| `logins` | integer (int64) | yes | The main account's household logins now. |
| `max_logins` | integer (int64) | yes | The most household logins the main account may have; 0 allows none. |
| `over_cap` | boolean | yes | The household has more logins than its cap: they keep working, and no new one can be made until it is back under. |

### BloemHouseholdLoginCreateRequest

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `email` | string |  | Email address; omitted, the login has none and its password is reset by an administrator. |
| `max_profiles` | integer (int64) | yes | Profiles the login may have; at least 1. |
| `max_streams` | integer (int64) | yes | Concurrent streams the login may use; at least 1. |
| `max_transcodes` | integer (int64) |  | Concurrent transcodes the login may run. 0 is unlimited, so a login without transcodes sends transcode_allowed false instead. |
| `password` | string | yes | Initial password. It must pass the server's password policy (GET /api/v2/auth/password-policy): at least 8 characters by default, and never more than 72 bytes. |
| `profile_name` | string | yes | Name of the login's first profile. |
| `require_password_change` | boolean |  | Make the password temporary: the login must choose a new one at its first sign-in before it can do anything else. |
| `transcode_allowed` | boolean |  | Whether the login may transcode; omitted follows the plan. |
| `username` | string | yes | Sign-in name of the login. |

### BloemHouseholdLoginListResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `logins` | array of [`BloemHouseholdLoginSummary`](#bloemhouseholdloginsummary) | yes |  |

### BloemHouseholdLoginMoveProfileRequest

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `email` | string |  | Email address; omitted, the login has none and its password is reset by an administrator. |
| `max_profiles` | integer (int64) | yes | Profiles the login may have; at least 1. |
| `max_streams` | integer (int64) | yes | Concurrent streams the login may use; at least 1. |
| `max_transcodes` | integer (int64) |  | Concurrent transcodes the login may run. 0 is unlimited, so a login without transcodes sends transcode_allowed false instead. |
| `password` | string | yes | Initial password. It must pass the server's password policy (GET /api/v2/auth/password-policy): at least 8 characters by default, and never more than 72 bytes. |
| `profile_id` | string | yes | The main account's profile that becomes the login's only profile, with its history, lists, settings and PIN. Not the main account's primary profile. |
| `require_password_change` | boolean |  | Make the password temporary: the login must choose a new one at its first sign-in before it can do anything else. |
| `transcode_allowed` | boolean |  | Whether the login may transcode; omitted follows the plan. |
| `username` | string | yes | Sign-in name of the login. |

### BloemHouseholdLoginMoveToMainResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `profile_ids` | array of string | yes | The login's profiles, now the main account's, in the order they moved. |

### BloemHouseholdLoginSummary

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `enabled` | boolean | yes |  |
| `household_disabled` | boolean | yes | Disabled because the main account is; it comes back with the main account. |
| `id` | integer (int64) | yes |  |
| `username` | string | yes |  |

### BloemHouseholdLoginView

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `access_group_id` | integer or null (int64) | yes |  |
| `applied_entitlement_revision` | integer (int64) |  |  |
| `audio_transcode_allowed` | boolean or null | yes |  |
| `created_at` | string (date-time) | yes |  |
| `download_allowed` | boolean or null | yes |  |
| `download_transcode_allowed` | boolean or null | yes |  |
| `effective_policy` | [`EffectivePolicyView`](#effectivepolicyview) | yes |  |
| `email` | string | yes |  |
| `enabled` | boolean | yes |  |
| `household_disabled` | boolean | yes | The login is disabled because its main account is. |
| `household_main_user_id` | integer (int64) | yes | The main account this login belongs to. |
| `id` | integer (int64) | yes |  |
| `last_active_at` | string (date-time) |  |  |
| `library_ids` | array of integer (int64) | yes |  |
| `max_playback_quality` | string or null | yes |  |
| `max_profiles` | integer (int64) | yes |  |
| `max_streams` | integer or null (int64) | yes |  |
| `max_transcodes` | integer or null (int64) | yes |  |
| `permissions` | array of string | yes |  |
| `requests_allowed` | boolean or null | yes |  |
| `role` | string | yes |  |
| `transcode_allowed` | boolean or null | yes |  |
| `updated_at` | string (date-time) | yes |  |
| `username` | string | yes |  |

### BloemHouseholdPoolRequest

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `max_streams` | integer or null (int64) | yes | Concurrent streams the household's accounts may use together; 0 is unlimited. |
| `max_transcodes` | integer or null (int64) | yes | Concurrent transcodes the household's accounts may run together; 0 is unlimited. |

### BloemHouseholdPoolView

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `account_id` | integer (int64) | yes | The main account. |
| `logins` | integer (int64) | yes | The main account's household logins. The pool applies only while there is at least one. |
| `max_streams` | integer (int64) | yes | Concurrent streams the household's accounts may use together; 0 is unlimited. |
| `max_transcodes` | integer (int64) | yes | Concurrent transcodes the household's accounts may run together; 0 is unlimited. |
| `streams_in_use` | integer (int64) | yes | Streams the main account and its logins hold now. |
| `transcodes_in_use` | integer (int64) | yes | Of those, the ones transcoding. |

### BloemJSONInputStruct {}Body

Type: object.

### BloemLibraryFigure

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `audiobooks` | integer (int64) | yes |  |
| `ebooks` | integer (int64) | yes |  |
| `enabled` | boolean | yes |  |
| `episodes` | integer (int64) | yes |  |
| `library_id` | integer (int64) | yes |  |
| `movies` | integer (int64) | yes |  |
| `name` | string | yes |  |
| `series` | integer (int64) | yes |  |
| `type` | string | yes | Library kind (movies, series, mixed, audiobooks, ebooks, ...) |

### BloemLibraryFigures

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `counted_at` | string (date-time) | yes | When the snapshot was read (UTC) |
| `libraries` | array of [`BloemLibraryFigure`](#bloemlibraryfigure) | yes | Every library, in the server's library order |

### BloemNativeRevisionConflict

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `current_revision` | integer (int64) |  | Current authorization revision when supplied for authorization_state_changed. Its scope follows the operation (organization policy, membership or person security); absent for other conflicts. |
| `error` | string | yes |  |
| `message` | string | yes |  |

### BloemNativeValidationError

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `error` | string: `validation_failed` | yes |  |
| `fields` | object of string | yes | Validation messages keyed by request field. |
| `message` | string | yes |  |

### BloemNewArrival

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `added_at` | string (date-time) | yes | When the film, or the series' newest episode, was first seen in a chosen library |
| `content_id` | string | yes |  |
| `kind` | string: `movie`, `series` | yes |  |
| `new_episodes` | integer (int64) | yes |  |
| `new_series` | boolean | yes |  |
| `title` | string | yes |  |
| `year` | integer (int64) |  |  |

### BloemNewArrivals

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `items` | array of [`BloemNewArrival`](#bloemnewarrival) | yes |  |
| `since` | string (date-time) | yes | Start of the window (UTC) |

### BloemOrganization

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `default` | boolean | yes | True for the organization a client should select when the viewer has not chosen one. |
| `id` | string | yes | Organization identity. |
| `membership_id` | string | yes | The membership granting this account access. |
| `membership_role` | string | yes | The role this membership carries. |
| `name` | string | yes | Display name. |
| `policy_revision` | integer (int64) | yes | Increments when this organization's access policy changes. |
| `security_revision` | integer (int64) | yes | Increments when credentials or sessions are invalidated. |
| `slug` | string | yes | URL-safe short name. |

### BloemOrganizationBranding

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `accent_color` | string | yes |  |
| `assets` | object of string | yes |  |
| `default_theme` | string | yes |  |
| `login_subtitle` | string | yes |  |
| `server_name` | string | yes |  |

### BloemOrganizationBrandingAssetForm

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `file` | string (binary) | yes | The image: PNG, JPEG or WebP for every kind; favicon also accepts ICO and SVG. Per-kind caps: 8 MiB (wordmark, mark), 1 MiB (favicon), 12 MiB (login_bg). |

### BloemOrganizationBrandingAssetResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `kind` | string | yes |  |
| `ref` | string | yes |  |

### BloemOrganizationBrandingUpdate

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `accent_color` | string |  |  |
| `default_theme` | string |  |  |
| `login_subtitle` | string |  |  |
| `server_name` | string |  |  |

### BloemOrganizationDomain

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `created_at` | string (date-time) | yes | When it was registered. |
| `host` | string | yes | The registered host, lower case. |
| `organization_id` | string | yes | The organization the host belongs to. |
| `primary` | boolean | yes | Whether this is the organization's primary domain, the address its links use. |
| `source` | string: `platform`, `garden` | yes | Who registered it: the platform administrator, or the storefront with its API key. |

### BloemOrganizationDomainRequest

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `host` | string | yes |  |
| `primary` | boolean | yes |  |

### BloemOrganizationDomainResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `domain` | [`BloemOrganizationDomain`](#bloemorganizationdomain) | yes |  |

### BloemOrganizationDomainsResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `domains` | array of [`BloemOrganizationDomain`](#bloemorganizationdomain) | yes |  |

### BloemOrganizationEntitlementRead

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `audit_history_href` | string | yes |  |
| `last_reconciled_at` | string or null (date-time) | yes |  |
| `library_ids` | array of integer (int64) or null | yes |  |
| `managed_default_group` | [`BloemEntitlementManagedGroup`](#bloementitlementmanagedgroup) or null | yes |  |
| `template_key` | string | yes |  |
| `template_revision` | integer (int64) | yes |  |
| `tenant_limits` | [`BloemOrganizationEntitlementReadTenantLimitsStruct`](#bloemorganizationentitlementreadtenantlimitsstruct) | yes |  |

### BloemOrganizationEntitlementReadTenantLimitsStruct

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `slots` | integer (int64) | yes |  |
| `transcodes` | integer (int64) | yes |  |

### BloemOrganizationEntitlementResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `entitlement` | [`LibraryEntitlement`](#libraryentitlement) | yes |  |

### BloemOrganizationEntitlementUpdate

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `expected_revision` | integer (int64) | yes |  |
| `status` | string: `active`, `suspended` | yes |  |

### BloemOrganizationGroupListItem

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `allowed_permissions` | array of string or null | yes |  |
| `audio_transcode_allowed` | boolean | yes |  |
| `created_at` | string (date-time) | yes | RFC 3339 instant in UTC with millisecond precision |
| `description` | string | yes |  |
| `download_allowed` | boolean | yes |  |
| `download_transcode_allowed` | boolean | yes |  |
| `id` | string | yes | Opaque identifier |
| `is_default` | boolean | yes |  |
| `library_ids` | array of string or null | yes |  |
| `max_local_stream_bitrate_kbps` | integer (int64) | yes | Local per-stream bitrate ceiling in kbps; 0 means unlimited |
| `max_playback_quality` | string | yes |  |
| `max_profiles` | integer (int64) | yes | Household profiles each member account may have, unless the account overrides it |
| `max_remote_stream_bitrate_kbps` | integer (int64) | yes | Remote per-stream bitrate ceiling in kbps; 0 means unlimited |
| `max_streams` | integer (int64) | yes |  |
| `max_transcodes` | integer (int64) | yes |  |
| `member_count` | integer (int64) | yes |  |
| `name` | string | yes |  |
| `profile_count` | integer (int64) | yes | Profiles the group assigns; deleting the group reassigns them to the organization's default group |
| `requests_allowed` | boolean | yes |  |
| `transcode_allowed` | boolean | yes |  |
| `updated_at` | string (date-time) | yes | RFC 3339 instant in UTC with millisecond precision |

### BloemOrganizationGroupMutationResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `group` | [`AdminAccessGroup`](#adminaccessgroup) | yes |  |
| `policy_revision` | integer (int64) | yes |  |

### BloemOrganizationGroupResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `group` | [`AdminAccessGroup`](#adminaccessgroup) | yes |  |

### BloemOrganizationGroupWrite

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `allowed_permissions` | array of string or null |  |  |
| `audio_transcode_allowed` | boolean |  |  |
| `description` | string |  |  |
| `download_allowed` | boolean |  |  |
| `download_transcode_allowed` | boolean |  |  |
| `expected_revision` | integer (int64) | yes |  |
| `is_default` | boolean |  |  |
| `library_ids` | array of string or null |  |  |
| `max_local_stream_bitrate_kbps` | integer (int64) |  |  |
| `max_playback_quality` | string |  |  |
| `max_profiles` | integer (int64) |  | Household profiles each member account may have; 5 when a new group omits it |
| `max_remote_stream_bitrate_kbps` | integer (int64) |  |  |
| `max_streams` | integer (int64) |  |  |
| `max_transcodes` | integer (int64) |  |  |
| `name` | string |  |  |
| `requests_allowed` | boolean |  |  |
| `transcode_allowed` | boolean |  |  |

### BloemOrganizationGroupsResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `groups` | array of [`BloemOrganizationGroupListItem`](#bloemorganizationgrouplistitem) | yes |  |

### BloemOrganizationInvitationCreate

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `access_group_id` | integer (int64) |  |  |
| `create_profile` | boolean |  | Defaults to true. |
| `delivery` | string: `link` |  | Silo's delivery field. link: create a link to share, with no address; the invitee enters their email at accept. Omitted: the link is bound to email. Nothing is emailed either way, so Silo's email value is refused. Advertised by organization_invitation_links_v1. |
| `email` | string |  | Required unless delivery is link, which forbids it. Becomes the invitee's sign-in username. |
| `expected_revision` | integer (int64) | yes |  |
| `library_ids` | array of integer (int64) or null |  |  |
| `note` | string |  |  |
| `show_tour` | boolean |  | Defaults to true. |

### BloemOrganizationInvitationResendResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `claim_token` | string | yes | Single-use claim token returned only by this rotation response. The server retains only its hash; later reads cannot recover it. Treat it as a secret and deliver it directly to the invitee. |
| `invitation` | [`AdminInvitation`](#admininvitation) | yes |  |

### BloemOrganizationInvitationRevision

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `expected_revision` | integer (int64) | yes | Current organization policy revision from the reviewed administrative context; not an invitation revision. A mismatch returns 409 authorization_state_changed with current_revision. |

### BloemOrganizationInvitationsResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `invitations` | array of [`AdminInvitation`](#admininvitation) | yes |  |

### BloemOrganizationLibrariesResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `libraries` | array of [`LibraryProjection`](#libraryprojection) | yes |  |

### BloemOrganizationSummaryResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `organization` | [`OrganizationSummary`](#organizationsummary) | yes |  |

### BloemOrganizationsOutputBody

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `organizations` | array of [`BloemOrganization`](#bloemorganization) | yes | Active memberships in active, owned organizations. Empty, never null. |

### BloemPeopleJobResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `job` | [`BulkResult`](#bulkresult) | yes |  |

### BloemPeopleMembershipUpdate

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `expected_revision` | integer (int64) | yes | Person security_revision, not organization policy_revision. |
| `status` | string: `active`, `suspended` | yes |  |

### BloemPeoplePreviewRequest

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `command` | [`BloemPolicyCommand`](#bloempolicycommand) | yes |  |
| `selection_token` | string | yes |  |

### BloemPeoplePreviewResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `preview` | [`PolicyPreview`](#policypreview) | yes |  |

### BloemPeopleProfileUpdate

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `expected_revision` | integer (int64) | yes | Person security_revision, not organization policy_revision. |
| `group_id` | integer (int64) | yes |  |

### BloemPeopleSelectionRequest

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `active_since` | string (date-time) |  |  |
| `group_ids` | array of integer (int64) or null |  |  |
| `query` | string |  |  |
| `sort` | string |  |  |
| `status` | array of string or null |  |  |

### BloemPeopleSelectionResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `selection` | [`Selection`](#selection) | yes |  |

### BloemPersonResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `person` | [`PersonSummary`](#personsummary) | yes |  |

### BloemPlatformAccountCreateRequest

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `access_group_id` | integer (int64) |  |  |
| `audio_transcode_allowed` | boolean |  |  |
| `create_default_profile` | boolean |  |  |
| `default_profile_name` | string |  |  |
| `download_allowed` | boolean |  |  |
| `download_transcode_allowed` | boolean |  |  |
| `email` | string | yes | Email address. |
| `enabled` | boolean |  | A new account is enabled; false disables it straight after it is created. |
| `entitlement_template_key` | string |  | With entitlement_template_revision, the plan to put the account on. |
| `entitlement_template_revision` | integer (int64) |  | The exact plan revision. |
| `library_ids` | array of integer (int64) |  | Library IDs; null or omitted means every library. |
| `max_playback_quality` | string |  |  |
| `max_profiles` | integer (int64) |  |  |
| `max_streams` | integer (int64) |  |  |
| `max_transcodes` | integer (int64) |  |  |
| `password` | string | yes | Initial password. It must pass the server's password policy (GET /api/v2/auth/password-policy): at least 8 characters by default, and never more than 72 bytes. |
| `permissions` | array of string |  |  |
| `requests_allowed` | boolean |  |  |
| `require_password_change` | boolean |  | The account must replace its password at first sign-in. |
| `role` | string |  | user (the default) or admin. |
| `transcode_allowed` | boolean |  |  |
| `username` | string | yes | Sign-in name. |

### BloemPlatformAccountUpdateBody

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `access_group_id` | integer or null (int64) |  | null: no access group. |
| `audio_transcode_allowed` | boolean or null |  |  |
| `download_allowed` | boolean or null |  |  |
| `download_transcode_allowed` | boolean or null |  |  |
| `email` | string |  |  |
| `enabled` | boolean |  |  |
| `entitlement_template_key` | string |  | With entitlement_template_revision, the plan to move the account to. |
| `entitlement_template_revision` | integer (int64) |  | The exact plan revision. |
| `library_ids` | array of integer (int64) or null |  | null: every library. |
| `max_playback_quality` | string or null |  |  |
| `max_profiles` | integer or null (int64) |  | null clears the account's own value. |
| `max_streams` | integer or null (int64) |  |  |
| `max_transcodes` | integer or null (int64) |  |  |
| `password` | string |  | A new password. It must pass the server's password policy (GET /api/v2/auth/password-policy): at least 8 characters by default, and never more than 72 bytes. |
| `permissions` | array of string |  |  |
| `requests_allowed` | boolean or null |  |  |
| `role` | string |  | user or admin. |
| `transcode_allowed` | boolean or null |  |  |
| `username` | string |  |  |

### BloemPlatformIssueReporting

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `enabled` | boolean | yes | Whether the organization's viewers may report issues; reporting also needs Silo's platform switch on. |

### BloemPlatformMembershipCreate

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `account_id` | integer (int64) | yes |  |
| `expected_revision` | integer (int64) | yes | Organization policy revision. |
| `legacy_role` | string: `admin`, `user` | yes |  |
| `status` | string: `invited`, `active`, `suspended` |  |  |

### BloemPlatformMembershipResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `membership` | [`Membership`](#membership) | yes |  |
| `organization` | [`Organization`](#organization) | yes |  |

### BloemPlatformMembershipUpdate

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `expected_revision` | integer (int64) | yes | Membership security revision. |
| `legacy_role` | string: `admin`, `user` |  |  |
| `status` | string: `invited`, `active`, `suspended` |  |  |

### BloemPlatformMembershipsResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `memberships` | array of [`MembershipSummary`](#membershipsummary) | yes |  |
| `next_cursor` | string |  |  |

### BloemPlatformOrgLibrariesOutput

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `libraries` | array of [`PlatformLibraryGrant`](#platformlibrarygrant) | yes |  |

### BloemPlatformOrganizationCreate

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `name` | string | yes |  |
| `owner_account_id` | integer (int64) | yes |  |
| `slug` | string | yes |  |

### BloemPlatformOrganizationResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `organization` | [`Organization`](#organization) | yes |  |

### BloemPlatformOrganizationUpdate

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `expected_revision` | integer (int64) | yes |  |
| `name` | string |  |  |
| `slug` | string |  |  |

### BloemPlatformOrganizationsResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `next_cursor` | string |  |  |
| `organizations` | array of [`OrganizationSummary`](#organizationsummary) | yes |  |

### BloemPlatformOwnershipTransfer

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `confirmed` | boolean: `True` | yes |  |
| `expected_revision` | integer (int64) | yes |  |
| `owner_account_id` | integer (int64) | yes |  |
| `password` | string | yes | Current actor account password, required for reauthentication. |

### BloemPlatformPolicyPreviewRequest

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `account_ids` | array of integer (int64) | yes |  |
| `command` | [`BloemPolicyCommand`](#bloempolicycommand) | yes |  |

### BloemPlatformPolicyPreviewResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `preview` | [`PolicyPreview`](#policypreview) | yes |  |
| `selection` | [`Selection`](#selection) | yes |  |

### BloemPolicyBulkAction

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `command` | [`BloemPolicyCommand`](#bloempolicycommand) | yes |  |
| `confirmation_token` | string | yes |  |
| `idempotency_key` | string |  | Required unless supplied by the Idempotency-Key header; when both are present they must match. |
| `selection_token` | string | yes |  |

### BloemPolicyCommand

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `cohort_id` | string |  |  |
| `include_custom_profiles` | boolean |  |  |
| `kind` | string | yes |  |
| `name` | string |  |  |
| `patch` | [`PolicyPatch`](#policypatch) |  |  |
| `template_key` | string |  |  |
| `template_revision` | integer (int64) |  |  |

### BloemPolicyDecisionResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `decision` | [`PolicyDecisionExplanation`](#policydecisionexplanation) | yes |  |

### BloemPolicyDecisionsResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `decisions` | array of [`PolicyDecisionExplanation`](#policydecisionexplanation) | yes |  |
| `next_cursor` | string |  |  |

### BloemRevisionRequest

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `expected_revision` | integer (int64) | yes |  |

### BloemSupportConflict

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `capability` | string: `email`, `link` |  | With capability_not_configured: the delivery this server cannot make. |
| `current_revision` | integer (int64) |  | With authorization_state_changed: the person's security_revision, or the profile's revision for a profile write. |
| `error` | string | yes |  |
| `message` | string | yes |  |
| `reason` | string: `self`, `platform_account`, `organization_owner`, `organization_admin` |  | With target_protected: why the person is protected from this actor. |

### BloemSupportDevicesResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `devices` | array of [`DeviceView`](#deviceview) | yes |  |

### BloemSupportProfileCreate

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `group_id` | integer (int64) |  | An access group of this organization. Defaults to the group the account's other profiles inherit. |
| `name` | string | yes | Unique among the account's profiles, case-insensitively. Surrounding space is trimmed. |

### BloemSupportProfileOnlyResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `profile` | [`ProfileSummary`](#profilesummary) | yes |  |

### BloemSupportProfileRename

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `expected_revision` | integer (int64) | yes | The profile's own revision (profiles[].revision), not the person's security_revision. |
| `name` | string | yes |  |

### BloemSupportProfileResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `person` | [`PersonSummary`](#personsummary) | yes |  |
| `profile` | [`ProfileSummary`](#profilesummary) | yes |  |

### BloemSupportProfileRevision

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `expected_revision` | integer (int64) | yes | The profile's own revision (profiles[].revision), not the person's security_revision. |

### BloemSupportReset

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `delivery` | string: `email`, `link` | yes |  |
| `delivery_status` | string: `not_requested`, `sent`, `failed_or_unknown` | yes | not_requested for link. For email, sent or failed_or_unknown: the link is live either way, and issuing again replaces it. |
| `expires_at` | string (date-time) | yes |  |
| `reset_url` | string |  | link delivery only. A bearer credential: shown once, never stored in audit or logs. The host is the target organization's primary domain. |

### BloemSupportResetRequest

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `delivery` | string: `email`, `link` | yes | email sends the link to the account's own address (valid 24 hours); link returns it once in this response for the administrator to hand over (valid 4 hours). |
| `expected_revision` | integer (int64) | yes | The person's security_revision. It is checked, not raised: issuing a link does not sign the person out. |

### BloemSupportResetResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `person` | [`PersonSummary`](#personsummary) | yes |  |
| `reset` | [`BloemSupportReset`](#bloemsupportreset) | yes |  |

### BloemSupportRevoked

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `sessions` | integer (int64) | yes |  |

### BloemSupportSessionsResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `sessions` | array of [`SessionView`](#sessionview) | yes | Live sessions, newest first, at most 50. No IP address and no impersonation sessions. |

### BloemSupportSignOutResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `person` | [`PersonSummary`](#personsummary) | yes | With the raised security_revision. |
| `revoked` | [`BloemSupportRevoked`](#bloemsupportrevoked) | yes |  |

### BloemSupportStreamMessage

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `command_id` | string (uuid) | yes | Client-allocated canonical UUID naming this one command; a retry preserves it. |
| `message` | string | yes | Text displayed on the player. |
| `sequence` | integer (int64) | yes | Client-allocated positive order within this session. A command below the latest applied sequence is refused as stale (409 stale_sequence, X-Silo-Latest-Sequence). |
| `title` | string |  |  |

### BloemSupportStreamMessageReceipt

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `command_id` | string | yes |  |
| `delivery` | string: `dispatched`, `fallback_scheduled` | yes |  |
| `outcome` | string: `applied`, `replayed` | yes | applied (202): this request dispatched the command once. replayed (200): the identity was already applied; nothing was dispatched. |
| `sequence` | integer (int64) | yes |  |

### BloemSupportStreamStop

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `reason` | string |  | Shown to the player when it supports it. |

### BloemSupportStreamStopResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `already_revoked` | boolean | yes | The session was already stopped before this request. |
| `authority_revoked` | boolean | yes | The session's playback authority is durably revoked: media tokens and progress writes are refused from now on. Buffered media already delivered may still play out. |
| `client_notified` | boolean | yes | A dismissal was written to the player's realtime lane. It is never awaited; false means no lane was open. |
| `session_id` | string | yes |  |

### BloemSupportStreamsResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `next_cursor` | string |  |  |
| `streams` | array of [`SupportStream`](#supportstream) | yes | Live streams of this organization's members, ordered by session id. Only support fields: no IP address, node, routing, bitrate or codec. |

### BloemTenantCreateBody

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `entitlement_template_key` | string |  | Plan to apply to the organization. |
| `entitlement_template_revision` | integer (int64) |  | Exact revision of that plan. |
| `external_ref` | [`BloemTenantExternalRef`](#bloemtenantexternalref) | yes |  |
| `limits` | [`BloemTenantLimits`](#bloemtenantlimits) | yes |  |
| `name` | string | yes | Display name. |

### BloemTenantExternalRef

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `operator_id` | string |  | The storefront operator's reference. |
| `service_id` | string | yes | The storefront's service reference. Creation is idempotent on it. |

### BloemTenantLimits

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `slots` | integer (int64) | yes | Seats: the most members the organization may have. |
| `transcodes` | integer (int64) | yes | Video conversions shared by all members. |

### BloemTenantMemberCreateBody

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `email` | string | yes | Email address. |
| `password` | string | yes | Initial password. It must pass the server's password policy (GET /api/v2/auth/password-policy): at least 8 characters by default, and never more than 72 bytes. |
| `username` | string | yes | Sign-in name. |

### BloemTenantMemberPasswordBody

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `password` | string | yes | New password. It must pass the server's password policy (GET /api/v2/auth/password-policy): at least 8 characters by default, and never more than 72 bytes. |

### BloemTenantMemberUpdateBody

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `email` | string |  |  |
| `username` | string |  |  |

### BulkAction

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `group_id` | integer (int64) |  |  |
| `kind` | string | yes |  |
| `selection_token` | string | yes |  |

### BulkResult

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `failed` | array of [`RecordResult`](#recordresult) | yes |  |
| `job_id` | string | yes |  |
| `progress_current` | integer (int64) | yes |  |
| `progress_total` | integer (int64) | yes |  |
| `skipped` | array of [`RecordResult`](#recordresult) | yes |  |
| `status` | string | yes |  |
| `succeeded` | integer (int64) | yes |  |
| `target_cohort_id` | string |  |  |
| `target_cohort_revision` | integer (int64) |  |  |
| `target_group_id` | integer (int64) |  |  |

### CohortDistribution

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `cohort_id` | string |  |  |
| `cohort_revision` | integer (int64) |  |  |
| `count` | integer (int64) | yes |  |
| `group_id` | integer (int64) |  |  |
| `source_template_key` | string |  |  |
| `source_template_revision` | integer (int64) |  |  |
| `state` | string | yes |  |

### DeviceProfileView

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `profile_id` | string | yes |  |
| `profile_name` | string | yes |  |

### DeviceView

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `device_id` | string | yes |  |
| `last_seen_at` | string (date-time) | yes |  |
| `name` | string | yes |  |
| `platform` | string | yes |  |
| `profiles` | array of [`DeviceProfileView`](#deviceprofileview) | yes |  |

### EffectivePolicySnapshot

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `allowed_permissions` | array of string or null | yes |  |
| `audio_transcode_allowed` | boolean | yes |  |
| `download_allowed` | boolean | yes |  |
| `download_transcode_allowed` | boolean | yes |  |
| `library_ids` | array of integer (int64) or null | yes |  |
| `max_playback_quality` | string | yes |  |
| `max_profiles` | integer (int64) | yes |  |
| `max_streams` | integer (int64) | yes |  |
| `max_transcodes` | integer (int64) | yes |  |
| `playback_allowed` | boolean | yes |  |
| `requests_allowed` | boolean | yes |  |
| `transcode_allowed` | boolean | yes |  |

### EffectivePolicyView

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `audio_transcode_allowed` | boolean | yes |  |
| `download_allowed` | boolean | yes |  |
| `download_transcode_allowed` | boolean | yes |  |
| `library_ids` | array of integer (int64) | yes |  |
| `max_playback_quality` | string | yes |  |
| `max_profiles` | integer (int64) | yes |  |
| `max_streams` | integer (int64) | yes |  |
| `max_transcodes` | integer (int64) | yes |  |
| `permissions` | array of string | yes |  |
| `playback_allowed` | boolean | yes |  |
| `requests_allowed` | boolean | yes |  |
| `transcode_allowed` | boolean | yes |  |

### GroupDeletionImpact

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `default_group_id` | integer (int64) | yes |  |
| `profiles_reassigned` | integer (int64) | yes |  |

### LibraryEntitlement

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `id` | string | yes |  |
| `organization_id` | string | yes |  |
| `security_revision` | integer (int64) | yes |  |
| `status` | string | yes |  |

### LibraryProjection

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `access_kind` | string | yes |  |
| `entitlement` | [`LibraryEntitlement`](#libraryentitlement) |  |  |
| `folder_id` | integer (int64) | yes |  |
| `name` | string | yes |  |
| `type` | string | yes |  |

### Membership

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `account_id` | integer (int64) | yes |  |
| `id` | string | yes |  |
| `legacy_role` | string | yes |  |
| `organization_id` | string | yes |  |
| `security_revision` | integer (int64) | yes |  |
| `status` | string | yes |  |

### MembershipSummary

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `account_id` | integer (int64) | yes |  |
| `email` | string | yes |  |
| `id` | string | yes |  |
| `legacy_role` | string | yes |  |
| `organization_id` | string | yes |  |
| `security_revision` | integer (int64) | yes |  |
| `status` | string | yes |  |
| `username` | string | yes |  |

### OrgLiveTicket

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `channels` | array of string | yes |  |
| `expires_at` | string (date-time) | yes |  |
| `max_connection_seconds` | integer (int64) | yes |  |
| `protocol` | string | yes |  |
| `ticket` | string | yes |  |

### Organization

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `id` | string | yes |  |
| `is_default` | boolean | yes |  |
| `name` | string | yes |  |
| `owner_account_id` | integer (int64) |  |  |
| `policy_revision` | integer (int64) | yes |  |
| `slug` | string | yes |  |
| `status` | string | yes |  |

### OrganizationAuditEvent

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `action` | string | yes |  |
| `actor_account_id` | integer or null (int64) | yes |  |
| `actor_authority` | string or null | yes |  |
| `created_at` | string (date-time) | yes |  |
| `id` | integer (int64) | yes |  |
| `outcome` | string | yes |  |
| `reason` | string |  |  |
| `source` | string | yes |  |
| `support_access_id` | string |  |  |
| `target_id` | string | yes |  |

### OrganizationAuditPage

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `events` | array of [`OrganizationAuditEvent`](#organizationauditevent) | yes |  |
| `next_cursor` | string |  |  |

### OrganizationSummary

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `active_membership_count` | integer (int64) | yes |  |
| `entitlement_count` | integer (int64) | yes |  |
| `id` | string | yes |  |
| `is_default` | boolean | yes |  |
| `library_count` | integer (int64) | yes |  |
| `membership_count` | integer (int64) | yes |  |
| `name` | string | yes |  |
| `owner_account_id` | integer (int64) |  |  |
| `policy_revision` | integer (int64) | yes |  |
| `profile_count` | integer (int64) | yes |  |
| `slug` | string | yes |  |
| `status` | string | yes |  |

### Page

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `approximate_total` | integer (int64) | yes |  |
| `items` | array of [`PersonSummary`](#personsummary) | yes |  |
| `next_cursor` | string |  |  |

### PersonSummary

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `account_id` | integer (int64) | yes |  |
| `display_name` | string | yes |  |
| `email` | string | yes |  |
| `last_activity` | string (date-time) | yes |  |
| `legacy_role` | string | yes |  |
| `membership_id` | string | yes |  |
| `membership_status` | string | yes |  |
| `organization_id` | string | yes |  |
| `profiles` | array of [`ProfileSummary`](#profilesummary) | yes |  |
| `security_revision` | integer (int64) | yes |  |

### PlatformLibraryGrant

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `entitlement` | [`LibraryEntitlement`](#libraryentitlement) |  |  |
| `folder_id` | integer (int64) | yes |  |
| `granted` | boolean | yes |  |
| `name` | string | yes |  |
| `type` | string | yes |  |

### PlatformLibraryGrantResult

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `library` | [`PlatformLibraryGrant`](#platformlibrarygrant) | yes |  |
| `policy_revision` | integer (int64) | yes |  |

### PlatformLibraryRevokeResult

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `access_groups_pruned` | integer (int64) | yes |  |
| `folder_id` | integer (int64) | yes |  |
| `invitations_pruned` | integer (int64) | yes |  |
| `policy_revision` | integer (int64) | yes |  |
| `revoked` | boolean | yes |  |
| `users_pruned` | integer (int64) | yes |  |

### PolicyDecisionExplanation

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `action` | string | yes |  |
| `allowed` | boolean | yes |  |
| `group` | [`AdminGroupRef`](#admingroupref) | yes |  |
| `id` | integer (int64) | yes |  |
| `library_ceiling` | array of integer (int64) | yes |  |
| `organization` | [`AdminOrganizationRef`](#adminorganizationref) | yes |  |
| `policy_versions` | array of [`PolicyVersionRef`](#policyversionref) | yes |  |
| `reason_code` | string | yes |  |
| `resource` | object of any | yes |  |
| `subject` | [`AdminSubjectRef`](#adminsubjectref) | yes |  |
| `timestamp` | string (date-time) | yes |  |

### PolicyFieldDiff

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `changed_accounts` | integer (int64) | yes |  |
| `field` | string | yes |  |

### PolicyPatch

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `download_allowed` | boolean |  |  |
| `download_transcode_allowed` | boolean |  |  |
| `libraries` | [`SetOperationInt`](#setoperationint) |  |  |
| `max_playback_quality` | string |  |  |
| `max_profiles` | integer (int64) |  |  |
| `max_streams` | integer (int64) |  |  |
| `max_transcodes` | integer (int64) |  |  |
| `permissions` | [`SetOperationString`](#setoperationstring) |  |  |
| `playback_allowed` | boolean |  |  |
| `requests_allowed` | boolean |  |  |
| `transcode_allowed` | boolean |  |  |

### PolicyPreview

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `already_compliant` | integer (int64) | yes |  |
| `confirmation_expires_at` | string (date-time) | yes |  |
| `confirmation_token` | string | yes |  |
| `current_cohorts` | array of [`CohortDistribution`](#cohortdistribution) | yes |  |
| `custom_profiles_will_move` | integer (int64) | yes |  |
| `custom_profiles_will_remain` | integer (int64) | yes |  |
| `diff` | array of [`PolicyFieldDiff`](#policyfielddiff) | yes |  |
| `excluded` | integer (int64) | yes |  |
| `ineligible_or_stale` | integer (int64) | yes |  |
| `inherited_profiles_will_move` | integer (int64) | yes |  |
| `matched` | integer (int64) | yes |  |
| `selection_expires_at` | string (date-time) | yes |  |
| `target` | [`PolicyTarget`](#policytarget) | yes |  |

### PolicyTarget

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `cohort_id` | string |  |  |
| `cohort_revision` | integer (int64) |  |  |
| `group_id` | integer (int64) |  |  |
| `kind` | string | yes |  |
| `name` | string |  |  |
| `parent_cohort_id` | string |  |  |
| `policy` | [`PolicyView`](#policyview) | yes |  |
| `policy_digest` | string | yes |  |
| `template_key` | string |  |  |
| `template_revision` | integer (int64) |  |  |

### PolicyVersionRef

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `kind` | string | yes |  |
| `name` | string |  |  |
| `version` | integer (int64) | yes |  |

### PolicyView

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `allowed_permissions` | array of string or null | yes |  |
| `download_allowed` | boolean | yes |  |
| `download_transcode_allowed` | boolean | yes |  |
| `library_ids` | array of integer (int64) or null | yes |  |
| `max_playback_quality` | string | yes |  |
| `max_profiles` | integer (int64) | yes |  |
| `max_streams` | integer (int64) | yes |  |
| `max_transcodes` | integer (int64) | yes |  |
| `playback_allowed` | boolean | yes |  |
| `requests_allowed` | boolean | yes |  |
| `transcode_allowed` | boolean | yes |  |

### ProfileCreateRequest

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `allowed_library_ids` | array of integer (int64) | yes |  |
| `auto_play_next_preview` | boolean | yes |  |
| `auto_skip_credits` | boolean | yes |  |
| `auto_skip_intro` | boolean | yes |  |
| `auto_skip_recap` | boolean | yes |  |
| `avatar` | string |  |  |
| `is_child` | boolean | yes |  |
| `language` | string |  |  |
| `library_restrictions_enabled` | boolean | yes |  |
| `max_content_rating` | string |  |  |
| `max_playback_quality` | string | yes |  |
| `name` | string | yes |  |
| `pin` | string |  |  |
| `preferred_metadata_language` | string |  |  |
| `quality_preference` | string |  |  |
| `show_forced_subtitles` | boolean |  |  |
| `subtitle_language` | string |  |  |
| `subtitle_mode` | string |  |  |

### ProfilePolicySnapshot

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `group_id` | integer (int64) | yes |  |
| `inherits_account` | boolean | yes |  |
| `policy` | [`EffectivePolicySnapshot`](#effectivepolicysnapshot) | yes |  |
| `profile_id` | string | yes |  |
| `profile_name` | string | yes |  |
| `state` | string | yes |  |

### ProfileSummary

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `group_id` | integer (int64) | yes |  |
| `group_name` | string | yes |  |
| `has_pin` | boolean | yes |  |
| `id` | string | yes |  |
| `is_primary` | boolean | yes |  |
| `name` | string | yes |  |
| `revision` | integer (int64) | yes |  |
| `updated_at` | string (date-time) | yes |  |

### ProfileUpdateRequest

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `allowed_library_ids` | array of integer (int64) |  |  |
| `auto_play_next_preview` | boolean |  |  |
| `auto_skip_credits` | boolean |  |  |
| `auto_skip_intro` | boolean |  |  |
| `auto_skip_recap` | boolean |  |  |
| `avatar` | string |  |  |
| `is_child` | boolean |  |  |
| `language` | string |  |  |
| `library_restrictions_enabled` | boolean |  |  |
| `max_content_rating` | string |  |  |
| `max_playback_quality` | string |  |  |
| `name` | string |  |  |
| `pin` | string |  |  |
| `preferred_metadata_language` | string |  |  |
| `quality_preference` | string |  |  |
| `show_forced_subtitles` | boolean |  |  |
| `subtitle_language` | string |  |  |
| `subtitle_mode` | string |  |  |

### ProfileView

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `allowed_library_ids` | array of integer (int64) | yes |  |
| `auto_play_next_preview` | boolean | yes |  |
| `auto_skip_credits` | boolean | yes |  |
| `auto_skip_intro` | boolean | yes |  |
| `auto_skip_recap` | boolean | yes |  |
| `avatar` | string |  |  |
| `avatar_source` | string |  |  |
| `avatar_url` | string |  |  |
| `created_at` | string | yes |  |
| `has_pin` | boolean | yes |  |
| `id` | string | yes |  |
| `is_child` | boolean | yes |  |
| `is_primary` | boolean | yes |  |
| `language` | string |  |  |
| `library_restrictions_enabled` | boolean | yes |  |
| `max_content_rating` | string |  |  |
| `max_playback_quality` | string | yes |  |
| `name` | string | yes |  |
| `preferred_metadata_language` | string |  |  |
| `quality_preference` | string |  |  |
| `show_forced_subtitles` | boolean | yes |  |
| `subtitle_language` | string |  |  |
| `subtitle_mode` | string |  |  |
| `updated_at` | string | yes |  |

### RecordResult

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `account_id` | integer (int64) | yes |  |
| `reason` | string | yes |  |

### SearchMirrorCopyStatus

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `done` | integer (int64) | yes | Documents copied so far. |
| `ratio` | number (double) | yes | done / total, 0 to 1. |
| `started_at` | string or null (date-time) | yes | When the copy began (UTC); null when unknown. |
| `total` | integer (int64) | yes | Documents the copy will hold; shown for progress only, so it may be 0 or approximate. |

### SearchMirrorStatus

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `configured` | boolean | yes | True when this server has the mirror address set. |
| `copy` | [`SearchMirrorCopyStatus`](#searchmirrorcopystatus) or null | yes | The full copy in progress; null when none. |
| `dead_letters` | integer (int64) | yes | Items the mirror could not index and set aside. |
| `error_since` | string or null (date-time) | yes | When the current run of failures began (UTC); null when there is none. |
| `key_source` | string | yes | Where the mirror's API key comes from: file, environment or none; an empty string when not configured. The key itself is never returned. |
| `lag_seconds` | number or null (double) | yes | Seconds between now and the moment the mirror is up to date as of; null when the mirror holds no bookmark yet. |
| `last_error` | string |  | The last failure, in English; omitted when there is none. |
| `last_full_copy_at` | string or null (date-time) | yes | When the mirror last finished a full copy (UTC); null when never. |
| `main_index` | string | yes | The index the main Meilisearch has published; empty when none. |
| `max_lag_seconds` | integer (int64) | yes | The longest lag, in seconds, before the mirror stops catching up and copies everything again; 0 until the mirror has run. |
| `mirror_index` | string | yes | The index the mirror has published; empty before the first copy. |
| `pending_events` | integer or null (int64) | yes | Outbox rows the mirror has not applied; null when the mirror holds nothing yet or the count was unavailable. |
| `pending_events_capped` | boolean | yes | True when pending_events stopped counting at its limit of 1,000,000. |
| `reason` | string |  | An English code saying why, such as past_cap or key_file_unreadable; omitted when there is none. |
| `role_swaps` | integer (int64) | yes | Failovers the mirror has handled. |
| `settling` | boolean | yes | True while a role swap is settling: the new main index is being brought up to date. |
| `settling_overdue` | boolean | yes | True when a swap has been settling for more than 30 minutes. |
| `source` | string | yes | Where the settings came from: environment, or an empty string when not configured. |
| `state` | string | yes | One of off, following, copying, waiting, unreachable, needs_full_copy, misconfigured, failing or settling. A newer server may send more. |
| `state_exists` | boolean | yes | True when this database holds mirror state, whether or not this server is configured. |
| `up_to_date_as_of` | string or null (date-time) | yes | Every change committed before this time (UTC) is on the mirror; null when the mirror holds no bookmark yet. |
| `url` | string | yes | The mirror's address with any user name and password removed; empty when not configured. |
| `warnings` | array of string | yes | Warning codes: configured_on_one_copy_only, settling_overdue and stood_down today; a newer server may send more. |

### Selection

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `excluded` | integer (int64) | yes |  |
| `expires_at` | string (date-time) | yes |  |
| `matched` | integer (int64) | yes |  |
| `token` | string | yes |  |

### SessionView

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `auth_method` | string | yes |  |
| `created_at` | string (date-time) | yes |  |
| `device_id` | string | yes |  |
| `device_name` | string | yes |  |
| `device_platform` | string | yes |  |
| `expires_at` | string (date-time) | yes |  |
| `id` | string | yes |  |
| `last_seen_at` | string or null (date-time) | yes |  |

### SetOperationInt

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `mode` | string | yes |  |
| `values` | array of integer (int64) |  |  |

### SetOperationString

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `mode` | string | yes |  |
| `values` | array of string |  |  |

### SupportCapabilities

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `devices` | boolean | yes |  |
| `password_reset` | [`SupportCapabilitiesPasswordResetStruct`](#supportcapabilitiespasswordresetstruct) | yes |  |
| `profiles` | [`SupportCapabilitiesProfilesStruct`](#supportcapabilitiesprofilesstruct) | yes |  |
| `sessions` | boolean | yes |  |
| `streams` | [`SupportCapabilitiesStreamsStruct`](#supportcapabilitiesstreamsstruct) | yes |  |

### SupportCapabilitiesPasswordResetStruct

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `email` | boolean | yes |  |
| `link` | boolean | yes |  |

### SupportCapabilitiesProfilesStruct

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `add` | boolean | yes |  |
| `clear_pin` | boolean | yes |  |
| `remove` | boolean | yes |  |
| `rename` | boolean | yes |  |

### SupportCapabilitiesStreamsStruct

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `list` | boolean | yes |  |
| `message` | boolean | yes |  |
| `stop` | boolean | yes |  |

### SupportStream

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `account_id` | integer (int64) | yes |  |
| `audio_decision` | string | yes |  |
| `can_message` | boolean | yes |  |
| `can_stop` | boolean | yes |  |
| `device` | [`SupportStreamDevice`](#supportstreamdevice) | yes |  |
| `duration_seconds` | integer or null (int64) | yes |  |
| `episode_number` | integer (int64) |  |  |
| `is_paused` | boolean | yes |  |
| `media_type` | string | yes |  |
| `person_name` | string | yes |  |
| `play_method` | string | yes |  |
| `position_seconds` | number (double) | yes |  |
| `profile_id` | string | yes |  |
| `profile_name` | string | yes |  |
| `season_number` | integer (int64) |  |  |
| `series_name` | string |  |  |
| `session_id` | string | yes |  |
| `started_at` | string (date-time) | yes |  |
| `title` | string | yes |  |
| `updated_at` | string (date-time) | yes |  |
| `video_decision` | string | yes |  |

### SupportStreamDevice

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `app` | string | yes |  |
| `id` | string | yes |  |
| `name` | string | yes |  |
| `platform` | string | yes |  |

### TenantMemberResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `email` | string | yes |  |
| `status` | string | yes |  |
| `user_id` | integer (int64) | yes |  |
| `username` | string | yes |  |

### TenantResponse

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `applied_entitlement_revision` | integer (int64) |  |  |
| `external_ref` | [`TenantResponseExternalRefStruct`](#tenantresponseexternalrefstruct) | yes |  |
| `frozen` | boolean | yes |  |
| `frozen_reason` | string |  |  |
| `limits` | [`TenantResponseLimitsStruct`](#tenantresponselimitsstruct) | yes |  |
| `name` | string | yes |  |
| `tenant_id` | string | yes |  |
| `usage` | [`TenantResponseUsageStruct`](#tenantresponseusagestruct) | yes |  |

### TenantResponseExternalRefStruct

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `operator_id` | string | yes |  |
| `service_id` | string | yes |  |

### TenantResponseLimitsStruct

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `slots` | integer (int64) | yes |  |
| `transcodes` | integer (int64) | yes |  |

### TenantResponseUsageStruct

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `slots_used` | integer (int64) | yes |  |
