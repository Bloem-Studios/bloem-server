package auth

// bloemEmailMatchCandidateSQL extends emailMatchCandidateSQL with Bloem's
// organization administrators. Bloem keeps organization authority outside
// users.role: an organization administrator holds a membership with
// legacy_role 'admin', and an organization's owner is named in
// organizations.owner_account_id, both with users.role 'user'. Either one is
// an administrator, so an email a provider asserts must never link to it, as
// it never links to a server admin, the Owner or a break-glass account. A
// membership of any status counts: a suspended administrator who is restored
// would otherwise come back signed in through the provider. The clause only
// adds AND terms, so it keeps the precedence of the expression it extends.
func bloemEmailMatchCandidateSQL(alias string) string {
	return ` AND NOT EXISTS (SELECT 1 FROM organization_memberships bloem_admin_m WHERE bloem_admin_m.account_id = ` + alias + `.id AND bloem_admin_m.legacy_role = 'admin')` +
		` AND NOT EXISTS (SELECT 1 FROM organizations bloem_owned_o WHERE bloem_owned_o.owner_account_id = ` + alias + `.id)`
}
