package connector

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	v2 "github.com/conductorone/baton-sdk/pb/c1/connector/v2"
	"github.com/conductorone/baton-sdk/pkg/annotations"
	"github.com/conductorone/baton-sdk/pkg/pagination"
	ent "github.com/conductorone/baton-sdk/pkg/types/entitlement"
	"github.com/conductorone/baton-sdk/pkg/types/grant"
	rs "github.com/conductorone/baton-sdk/pkg/types/resource"
	"github.com/vmware/govmomi"
	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/vim25/types"
)

const RoleMembershipEntitlement = "member"

type roleBuilder struct {
	resourceType *v2.ResourceType
	client       *govmomi.Client
}

func roleResource(role *types.AuthorizationRole) (*v2.Resource, error) {
	profile := map[string]interface{}{
		"role_id":        role.RoleId,
		"role_name":      role.Name,
		"system_defined": role.System,
		"privileges":     strings.Join(role.Privilege, ","),
	}

	roleID := strconv.FormatInt(int64(role.RoleId), 10)
	res, err := rs.NewRoleResource(
		role.Name,
		roleResourceType,
		roleID,
		nil,
		rs.WithResourceProfile(profile),
		rs.WithDescription(role.Info.GetDescription().Summary),
	)
	if err != nil {
		return nil, err
	}

	return res, nil
}

func (r *roleBuilder) ResourceType(ctx context.Context) *v2.ResourceType {
	return roleResourceType
}

func (r *roleBuilder) List(ctx context.Context, parentResourceID *v2.ResourceId, pToken *pagination.Token) ([]*v2.Resource, string, annotations.Annotations, error) {
	am := object.NewAuthorizationManager(r.client.Client)
	roles, err := am.RoleList(ctx)
	if err != nil {
		return nil, "", nil, fmt.Errorf("vmware-vcenter-connector: failed to list roles: %w", err)
	}

	var rv []*v2.Resource
	for _, role := range roles {
		rr, err := roleResource(&role)
		if err != nil {
			return nil, "", nil, fmt.Errorf("vmware-vcenter-connector: failed to create role resource: %w", err)
		}

		rv = append(rv, rr)
	}

	return rv, "", nil, nil
}

func (r *roleBuilder) Entitlements(ctx context.Context, resource *v2.Resource, _ *pagination.Token) ([]*v2.Entitlement, string, annotations.Annotations, error) {
	var rv []*v2.Entitlement

	// add assignment entitlement for representing a role assignment to a principal
	aOptions := []ent.EntitlementOption{
		ent.WithGrantableTo(userResourceType, groupResourceType),
		ent.WithDisplayName(fmt.Sprintf("Role %s %s", resource.DisplayName, RoleMembershipEntitlement)),
		ent.WithDescription(fmt.Sprintf("Role %s membership in vCenter Server", resource.DisplayName)),
	}

	rv = append(rv, ent.NewAssignmentEntitlement(resource, RoleMembershipEntitlement, aOptions...))

	return rv, "", nil, nil
}

func (r *roleBuilder) Grants(ctx context.Context, resource *v2.Resource, pToken *pagination.Token) ([]*v2.Grant, string, annotations.Annotations, error) {
	am := object.NewAuthorizationManager(r.client.Client)

	// parse role id to required int32
	roleID, err := strconv.ParseInt(resource.Id.Resource, 10, 32)
	if err != nil {
		return nil, "", nil, fmt.Errorf("vmware-vcenter-connector: failed to parse role id: %w", err)
	}

	// permissions represent how role is assigned to a principal
	permissions, err := am.RetrieveRolePermissions(ctx, int32(roleID))
	if err != nil {
		return nil, "", nil, fmt.Errorf("vmware-vcenter-connector: failed to list permissions for role %s: %w", resource.DisplayName, err)
	}

	rv, err := roleGrants(resource, permissions)
	if err != nil {
		return nil, "", nil, err
	}

	return rv, "", nil, nil
}

// principalName strips the domain from a vCenter permission principal
// ("VSPHERE.LOCAL\Admins" -> "Admins"), since users and groups are keyed on the
// SSO principal name alone.
func principalName(principal string) string {
	if i := strings.LastIndex(principal, `\`); i >= 0 {
		return principal[i+1:]
	}
	return principal
}

func roleGrants(resource *v2.Resource, permissions []types.Permission) ([]*v2.Grant, error) {
	var rv []*v2.Grant
	for _, perm := range permissions {
		name := principalName(perm.Principal)

		var principalID *v2.ResourceId
		var grantOpts []grant.GrantOption
		var err error
		if perm.Group {
			principalID, err = rs.NewResourceID(groupResourceType, name)

			// the SDK only accepts expansion sources that are entitlements on the grant principal
			grantOpts = append(grantOpts, grant.WithAnnotation(&v2.GrantExpandable{
				EntitlementIds: []string{fmt.Sprintf("group:%s:%s", name, GroupMembershipEntitlement)},
			}))
		} else {
			principalID, err = rs.NewResourceID(userResourceType, name)
		}

		if err != nil {
			return nil, fmt.Errorf("vmware-vcenter-connector: failed to create principal resource id: %w", err)
		}

		rv = append(rv, grant.NewGrant(
			resource,
			RoleMembershipEntitlement,
			principalID,
			grantOpts...,
		))
	}

	return rv, nil
}

func newRoleBuilder(client *govmomi.Client) *roleBuilder {
	return &roleBuilder{
		client:       client,
		resourceType: roleResourceType,
	}
}
