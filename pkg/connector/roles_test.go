package connector

import (
	"context"
	"testing"

	v2 "github.com/conductorone/baton-sdk/pb/c1/connector/v2"
	"github.com/conductorone/baton-sdk/pkg/annotations"
	"github.com/vmware/govmomi/vim25/types"
)

func testRoleResource(t *testing.T) *v2.Resource {
	t.Helper()
	res, err := roleResource(&types.AuthorizationRole{
		RoleId:    -1,
		Name:      "Admin",
		Privilege: []string{"System.View", "System.Read"},
		Info:      &types.Description{Label: "Admin", Summary: "Full access"},
	})
	if err != nil {
		t.Fatalf("roleResource: %v", err)
	}
	return res
}

func TestRoleEntitlementsOnlyMembership(t *testing.T) {
	ents, _, _, err := newRoleBuilder(nil).Entitlements(context.Background(), testRoleResource(t), nil)
	if err != nil {
		t.Fatalf("Entitlements: %v", err)
	}

	if len(ents) != 1 || ents[0].GetId() != "role:-1:member" {
		var ids []string
		for _, e := range ents {
			ids = append(ids, e.GetId())
		}
		t.Fatalf("got entitlements %v, want [role:-1:member]", ids)
	}
}

func TestPrincipalName(t *testing.T) {
	for in, want := range map[string]string{
		`VSPHERE.LOCAL\Administrators`: "Administrators",
		`CORP\jdoe`:                    "jdoe",
		"admin":                        "admin",
	} {
		if got := principalName(in); got != want {
			t.Errorf("principalName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRoleGrants(t *testing.T) {
	permissions := []types.Permission{
		{Principal: `VSPHERE.LOCAL\Admins`, Group: true},
		{Principal: `VSPHERE.LOCAL\alice`},
		{Principal: "root", Group: true},
	}

	grants, err := roleGrants(testRoleResource(t), permissions)
	if err != nil {
		t.Fatalf("roleGrants: %v", err)
	}

	want := map[string][]string{
		"group:Admins": {"group:Admins:member"},
		"user:alice":   nil,
		"group:root":   {"group:root:member"},
	}
	if len(grants) != len(want) {
		t.Fatalf("got %d grants, want %d", len(grants), len(want))
	}

	for _, g := range grants {
		if g.GetEntitlement().GetId() != "role:-1:member" {
			t.Errorf("grant entitlement: got %q, want role:-1:member", g.GetEntitlement().GetId())
		}

		key := g.GetPrincipal().GetId().GetResourceType() + ":" + g.GetPrincipal().GetId().GetResource()
		wantSources, ok := want[key]
		if !ok {
			t.Errorf("unexpected grant principal %q", key)
			continue
		}

		expandable := &v2.GrantExpandable{}
		annos := annotations.Annotations(g.GetAnnotations())
		found, err := annos.Pick(expandable)
		if err != nil {
			t.Fatalf("pick GrantExpandable: %v", err)
		}
		if wantSources == nil {
			if found {
				t.Errorf("%s: user grant should not be expandable", key)
			}
			continue
		}
		if !found || len(expandable.GetEntitlementIds()) != 1 || expandable.GetEntitlementIds()[0] != wantSources[0] {
			t.Errorf("%s: got expansion sources %v, want %v", key, expandable.GetEntitlementIds(), wantSources)
		}
	}
}
