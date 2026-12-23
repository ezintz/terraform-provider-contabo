package provider

import (
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Firewalls, private networks and VIP addresses.
func networkObjects() objects {
	return objects{
		resources: []func() resource.Resource{
			newFirewallResource, newFirewallAssignmentResource,
			newPrivateNetworkResource, newPrivateNetworkAssignmentResource,
			newVipAssignmentResource,
		},
		dataSources: []func() datasource.DataSource{
			newFirewallDataSource, newFirewallsDataSource, newFirewallPresetRulesDataSource,
			newPrivateNetworkDataSource, newPrivateNetworksDataSource,
			newVipDataSource, newVipsDataSource,
		},
	}
}

func textList(items []string) types.List {
	values := make([]attr.Value, 0, len(items))
	for _, item := range items {
		values = append(values, types.StringValue(item))
	}
	return types.ListValueMust(types.StringType, values)
}

// textsOf never returns nil: Contabo's description wants an empty list where
// Go would write null.
func textsOf(list types.List) []string {
	texts := make([]string, 0, len(list.Elements()))
	for _, element := range list.Elements() {
		if text, ok := element.(types.String); ok {
			texts = append(texts, text.ValueString())
		}
	}
	return texts
}

// commaSeparatedIDs is how Contabo takes several ids in one query parameter. Nil,
// for no filter at all, when nothing was given.
func commaSeparatedIDs(ids []types.Int64) *string {
	if len(ids) == 0 {
		return nil
	}
	texts := make([]string, 0, len(ids))
	for _, id := range ids {
		texts = append(texts, strconv.FormatInt(id.ValueInt64(), 10))
	}
	joined := strings.Join(texts, ",")
	return &joined
}

// outerAndServer splits the import id `<outer id>/<server id>`.
func outerAndServer(importID string) (outer string, server int64, ok bool) {
	outer, inner, found := strings.Cut(importID, "/")
	server, err := strconv.ParseInt(inner, 10, 64)
	return outer, server, found && outer != "" && err == nil
}
