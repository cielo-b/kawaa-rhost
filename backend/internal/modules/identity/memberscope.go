package identity

// Managing people for part of an organization. Whoever holds member.read or member.manage across the
// organization reaches everybody. Whoever holds it only at some sites, such as a washing station's
// Branch Admin, reaches the people who work at those sites and nowhere else.

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
)

const (
	memberRead   = "member.read"
	memberManage = "member.manage"
)

// worksOnlyAt is the SQL saying the member aliased m works at the sites in the parameter and nowhere
// else: they hold at least one role, every role is at one of those sites, and no permission has been
// allowed to them on top, since that would hold across the organization.
func worksOnlyAt(param string) string {
	return `(EXISTS (SELECT 1 FROM member_roles x WHERE x.member_id = m.id)
	  AND NOT EXISTS (SELECT 1 FROM member_roles x WHERE x.member_id = m.id
	                   AND (x.facility_id IS NULL OR NOT x.facility_id = ANY (` + param + `::uuid[])))
	  AND NOT EXISTS (SELECT 1 FROM member_permission_overrides o WHERE o.member_id = m.id AND o.effect = 'allow'))`
}

// onlyStationJobs is the SQL saying every role the member aliased m holds is one a station's
// administrator may give.
const onlyStationJobs = `NOT EXISTS (SELECT 1 FROM member_roles x JOIN roles xr ON xr.id = x.role_id
	 WHERE x.member_id = m.id AND NOT xr.station_delegable)`

// seesMember says whether the caller's member.read reaches this member. Everybody reaches themselves.
func seesMember(ctx context.Context, tx pgx.Tx, p *authz.Principal, memberID uuid.UUID) error {
	all, sites := p.Grants.FacilityScope(memberRead)
	if all || memberID == p.MemberID {
		return nil
	}
	var ok bool
	err := tx.QueryRow(ctx,
		`SELECT `+worksOnlyAt("$3")+` FROM organization_members m WHERE m.id = $1 AND m.organization_id = $2`,
		memberID, p.OrgID, db.UUIDStrings(sites)).Scan(&ok)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !ok) {
		return httpx.NotFound("member_not_found", "No such member.")
	}
	return err
}

// reachesMember says whether the caller may change this member at all. A site's manager is told
// nothing about people elsewhere, and may not change those at their site who hold more than the
// station jobs they could give, such as its director or another administrator.
func reachesMember(ctx context.Context, tx pgx.Tx, p *authz.Principal, memberID uuid.UUID) error {
	all, sites := p.Grants.FacilityScope(memberManage)
	if all {
		return nil
	}
	var here, jobs bool
	err := tx.QueryRow(ctx,
		`SELECT `+worksOnlyAt("$3")+`, `+onlyStationJobs+`
		   FROM organization_members m WHERE m.id = $1 AND m.organization_id = $2`,
		memberID, p.OrgID, db.UUIDStrings(sites)).Scan(&here, &jobs)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !here) {
		return httpx.NotFound("member_not_found", "No such member.")
	}
	if err != nil {
		return err
	}
	if !jobs || memberID == p.MemberID {
		return httpx.Forbidden("member_beyond_station",
			"This person holds more than your station's jobs. Ask whoever manages the organization's users.")
	}
	return nil
}

// checkMayAssign decides whether the actor may give a role at a place. Across the organization that is
// checkCanGrant's rule. A site's manager gives only station jobs, only at their own sites; they need
// not hold the permissions themselves, since looking after a station's staff is not doing their work.
func checkMayAssign(ctx context.Context, tx pgx.Tx, actor authz.Grants, roleID uuid.UUID, facility *uuid.UUID) error {
	if actor.HasOrgWide(memberManage) {
		return checkCanGrant(ctx, tx, actor, roleID, facility)
	}
	if facility == nil || !actor.HasAt(memberManage, *facility) {
		return httpx.Forbidden("outside_your_station", "You can give roles only at your own station and its collection sites.")
	}
	var delegable bool
	if err := tx.QueryRow(ctx, `SELECT station_delegable AND assignable FROM roles WHERE id = $1`, roleID).Scan(&delegable); err != nil {
		return err
	}
	if !delegable {
		return httpx.Forbidden("role_beyond_station", "Only whoever manages the organization's users can give this role.")
	}
	return nil
}

// checkOwnAccount holds a site's manager to accounts that are this organization's alone. A person's
// name, sign-in details and lock follow them everywhere, which is more than one station may decide.
func (s *Service) checkOwnAccount(ctx context.Context, p *authz.Principal, memberID uuid.UUID) error {
	if p.Grants.HasOrgWide(memberManage) {
		return nil
	}
	var userID uuid.UUID
	if err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var err error
		userID, err = memberAccount(ctx, tx, p, memberID)
		return err
	}); err != nil {
		return err
	}
	shared, err := s.usedElsewhere(ctx, userID, p.OrgID)
	if err != nil {
		return err
	}
	if shared {
		return httpx.Forbidden("account_beyond_organization",
			"This account is also used in another organization. Ask a platform administrator.")
	}
	return nil
}

// provisionAtSite adds a member on behalf of a site's manager. Every role is checked before anything is
// written, and the person must be new: taking on an account that already exists would hand a station
// somebody from elsewhere.
func (s *Service) provisionAtSite(ctx context.Context, tx pgx.Tx, p *authz.Principal, in AddMemberInput) (ProvisionResult, error) {
	for _, ra := range in.Roles {
		roleID, _, err := roleByCode(ctx, tx, p.OrgID, ra.RoleCode)
		if err != nil {
			return ProvisionResult{}, err
		}
		if err := checkMayAssign(ctx, tx, p.Grants, roleID, ra.FacilityID); err != nil {
			return ProvisionResult{}, err
		}
	}
	user := in.NewUser
	user.RequireNew = true
	res, err := s.ProvisionMember(ctx, tx, p.OrgID, user, in.Roles, nil)
	var he *httpx.Error
	if errors.As(err, &he) && he.Code == "user_exists" {
		// Without saying whose: that is not this station's to know.
		return res, httpx.Conflict("user_exists",
			"That email or phone number already has a Kawaa account. Ask whoever manages the organization's users to add them.")
	}
	return res, err
}

// markManageable says of each member whether the caller's member.manage reaches them.
func markManageable(ctx context.Context, tx pgx.Tx, p *authz.Principal, members []MemberView) error {
	if !p.Grants.Has(memberManage) || len(members) == 0 {
		return nil
	}
	all, sites := p.Grants.FacilityScope(memberManage)
	if all {
		for i := range members {
			members[i].Manageable = true
		}
		return nil
	}
	memberIDs := make([]uuid.UUID, len(members))
	for i, m := range members {
		memberIDs[i] = m.ID
	}
	rows, err := tx.Query(ctx,
		`SELECT m.id FROM organization_members m
		  WHERE m.id = ANY ($1::uuid[]) AND m.id <> $3 AND `+worksOnlyAt("$2")+` AND `+onlyStationJobs,
		db.UUIDStrings(memberIDs), db.UUIDStrings(sites), p.MemberID)
	if err != nil {
		return err
	}
	reached, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	set := map[uuid.UUID]bool{}
	for _, id := range reached {
		set[id] = true
	}
	for i := range members {
		members[i].Manageable = set[members[i].ID]
	}
	return nil
}
