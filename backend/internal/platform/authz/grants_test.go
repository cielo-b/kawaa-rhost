package authz

import (
	"testing"

	"github.com/google/uuid"
)

func TestGrantsScopes(t *testing.T) {
	siteA, siteB := uuid.New(), uuid.New()
	g := Grants{}
	g.Add("collection.create", &siteA)
	g.Add("farmer.read", nil)

	if !g.Has("collection.create") || g.HasOrgWide("collection.create") {
		t.Fatal("site-limited grant must not be org-wide")
	}
	if !g.HasAt("collection.create", siteA) || g.HasAt("collection.create", siteB) {
		t.Fatal("site-limited grant must only cover its site")
	}
	if !g.HasOrgWide("farmer.read") || !g.HasAt("farmer.read", siteB) {
		t.Fatal("org-wide grant must cover every site")
	}
	if g.Has("payment.approve") {
		t.Fatal("ungranted permission")
	}

	all, ids := g.FacilityScope("collection.create")
	if all || len(ids) != 1 || ids[0] != siteA {
		t.Fatalf("unexpected scope: all=%v ids=%v", all, ids)
	}

	// An org-wide grant wins over a site grant for the same permission.
	g.Add("collection.create", nil)
	if !g.HasOrgWide("collection.create") {
		t.Fatal("org-wide grant should override")
	}
}
