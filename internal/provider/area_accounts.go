package provider

import (
	"slices"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Users, roles, the API client and the accounts a login can act for.
func accountObjects() objects {
	return objects{
		resources: append([]func() resource.Resource{
			newUserResource, newRoleResource, newUserClientSecretResource, newAccountDefaultResource,
		}, userCommandResources()...),
		dataSources: []func() datasource.DataSource{
			newUserDataSource, newUsersDataSource, newUserClientDataSource, newUserIsPasswordSetDataSource,
			newRoleDataSource, newRolesDataSource, newAPIPermissionsDataSource, newAccountsDataSource,
		},
		ephemerals: []func() ephemeral.EphemeralResource{newUserSSOTokenEphemeral, newAccountTokenEphemeral},
	}
}

const (
	accountTenantText   = "Contabo's branch the account belongs to, for example `DE`."
	accountCustomerText = "Customer number of the account."
)

// accountIDSet leaves out repeated ids, which OpenTofu refuses in a set.
func accountIDSet(ids []int64) types.Set {
	ids = slices.Compact(slices.Sorted(slices.Values(ids)))
	elements := make([]attr.Value, 0, len(ids))
	for _, id := range ids {
		elements = append(elements, types.Int64Value(id))
	}
	return types.SetValueMust(types.Int64Type, elements)
}

func accountActionSet[T ~string](actions []T) types.Set {
	actions = slices.Compact(slices.Sorted(slices.Values(actions)))
	elements := make([]attr.Value, 0, len(actions))
	for _, action := range actions {
		elements = append(elements, types.StringValue(string(action)))
	}
	return types.SetValueMust(types.StringType, elements)
}
