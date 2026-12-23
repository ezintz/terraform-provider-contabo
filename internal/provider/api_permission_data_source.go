package provider

import (
	"context"
	"net/url"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type apiPermissionsDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*apiPermissionsDataSource)(nil)

func newAPIPermissionsDataSource() datasource.DataSource { return &apiPermissionsDataSource{} }

type apiPermissionsModel struct {
	APIName        types.String         `tfsdk:"api_name"`
	APIPermissions []apiPermissionModel `tfsdk:"api_permissions"`
}

type apiPermissionModel struct {
	APIName types.String `tfsdk:"api_name"`
	Actions types.Set    `tfsdk:"actions"`
}

func (d *apiPermissionsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_api_permissions"
}

func (d *apiPermissionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The parts of Contabo's API a role can be given permissions for, and the actions each one knows. " +
			"They are the values for `permissions` of `contabo_role`.",
		Attributes: map[string]schema.Attribute{
			"api_name": schema.StringAttribute{Optional: true, MarkdownDescription: "Only this part of the API, for example `/v1/compute/instances`."},
			"api_permissions": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The parts found, in the order Contabo returns them.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"api_name": schema.StringAttribute{Computed: true, MarkdownDescription: "Part of the API."},
					"actions":  schema.SetAttribute{ElementType: types.StringType, Computed: true, MarkdownDescription: "The actions it knows, out of `CREATE`, `READ`, `UPDATE` and `DELETE`."},
				}},
			},
		},
	}
}

func (d *apiPermissionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state apiPermissionsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// This is the one paged list whose answer has no pagination block. The link
	// to the last page says where to stop. Should that link carry no page number,
	// the walk ends at the first page that brings nothing new, which also holds
	// if Contabo ignores the page number and sends the whole list every time.
	state.APIPermissions = []apiPermissionModel{}
	seen := map[string]bool{}
	size := contabo.PageSize
	for page := int64(1); ; page++ {
		reply, err := d.client.RetrieveApiPermissionsListWithResponse(ctx, &contabo.RetrieveApiPermissionsListParams{
			Page: &page, Size: &size, ApiName: state.APIName.ValueStringPointer(),
		})
		if err == nil && reply.JSON200 == nil {
			err = errNoData
		}
		if err != nil {
			apiFailure(&resp.Diagnostics, "list the API permissions", err)
			return
		}
		foundNew := false
		for _, permission := range reply.JSON200.Data {
			if seen[permission.ApiName] {
				continue
			}
			seen[permission.ApiName] = true
			foundNew = true
			state.APIPermissions = append(state.APIPermissions, apiPermissionModel{
				APIName: types.StringValue(permission.ApiName),
				Actions: accountActionSet(permission.Actions),
			})
		}
		last, known := pageInLink(reply.JSON200.UnderscoreLinks.Last)
		if !foundNew || known && page >= last {
			break
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func pageInLink(link string) (int64, bool) {
	parsed, err := url.Parse(link)
	if err != nil {
		return 0, false
	}
	page, err := strconv.ParseInt(parsed.Query().Get("page"), 10, 64)
	return page, err == nil
}
