package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

// roleModel is a role as OpenTofu stores it, for the resource and both data
// sources alike.
type roleModel struct {
	ID                 types.Int64           `tfsdk:"id"`
	Name               types.String          `tfsdk:"name"`
	Admin              types.Bool            `tfsdk:"admin"`
	AccessAllResources types.Bool            `tfsdk:"access_all_resources"`
	Permissions        []rolePermissionModel `tfsdk:"permissions"`
	Type               types.String          `tfsdk:"type"`
	TenantID           types.String          `tfsdk:"tenant_id"`
	CustomerID         types.String          `tfsdk:"customer_id"`
}

type rolePermissionModel struct {
	APIName   types.String `tfsdk:"api_name"`
	Actions   types.Set    `tfsdk:"actions"`
	Resources types.Set    `tfsdk:"resources"`
}

func roleFromAPI(role contabo.RoleResponse) roleModel {
	model := roleModel{
		ID:                 types.Int64Value(role.RoleId),
		Name:               types.StringValue(role.Name),
		Admin:              types.BoolValue(role.Admin),
		AccessAllResources: types.BoolValue(role.AccessAllResources),
		Permissions:        []rolePermissionModel{},
		Type:               types.StringValue(role.Type),
		TenantID:           types.StringValue(role.TenantId),
		CustomerID:         types.StringValue(role.CustomerId),
	}
	if role.Permissions == nil {
		return model
	}
	for _, p := range *role.Permissions {
		permission := rolePermissionModel{
			APIName: types.StringValue(p.ApiName),
			Actions: accountActionSet(p.Actions),
			// The description lets Contabo leave the list out or send it empty;
			// both mean that no tag limits the permission.
			Resources: types.SetNull(types.Int64Type),
		}
		if p.Resources != nil && len(*p.Resources) > 0 {
			var tags []int64
			for _, tag := range *p.Resources {
				tags = append(tags, tag.TagId)
			}
			permission.Resources = accountIDSet(tags)
		}
		model.Permissions = append(model.Permissions, permission)
	}
	return model
}

// permissionsForAPI never returns nil: Contabo keeps the old permissions when
// the list is left out, so taking away the last one needs an empty list.
func (m roleModel) permissionsForAPI(ctx context.Context) (*[]contabo.PermissionRequest, diag.Diagnostics) {
	var diags diag.Diagnostics
	permissions := []contabo.PermissionRequest{}
	for _, p := range m.Permissions {
		permission := contabo.PermissionRequest{ApiName: p.APIName.ValueString()}
		var actions []string
		diags.Append(p.Actions.ElementsAs(ctx, &actions, false)...)
		for _, action := range actions {
			permission.Actions = append(permission.Actions, contabo.PermissionRequestActions(action))
		}
		if !p.Resources.IsNull() {
			var tags []int64
			diags.Append(p.Resources.ElementsAs(ctx, &tags, false)...)
			permission.Resources = &tags
		}
		permissions = append(permissions, permission)
	}
	return &permissions, diags
}

func readRole(ctx context.Context, client *contabo.ClientWithResponses, id int64) (roleModel, error) {
	reply, err := client.RetrieveRoleWithResponse(ctx, id, &contabo.RetrieveRoleParams{})
	if err != nil {
		return roleModel{}, err
	}
	role, err := one(reply.JSON200, func(e *contabo.FindRoleResponse) []contabo.RoleResponse { return e.Data })
	if err != nil {
		return roleModel{}, err
	}
	return roleFromAPI(role), nil
}
