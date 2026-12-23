package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

// roleAttributes describes a role that is only read. idGiven is true where the
// reader names the role by its id and false where the id is part of the answer.
func roleAttributes(idGiven bool) map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id":                   schema.Int64Attribute{Required: idGiven, Computed: !idGiven, MarkdownDescription: "Number Contabo gave the role."},
		"name":                 schema.StringAttribute{Computed: true, MarkdownDescription: "Name of the role."},
		"admin":                schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the role allows everything in the account."},
		"access_all_resources": schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the permissions apply to every object, whatever its tags."},
		"permissions": schema.SetNestedAttribute{
			Computed:            true,
			MarkdownDescription: "What the role allows, one entry per part of the API.",
			NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"api_name":  schema.StringAttribute{Computed: true, MarkdownDescription: "Part of the API, for example `/v1/compute/instances`."},
				"actions":   schema.SetAttribute{ElementType: types.StringType, Computed: true, MarkdownDescription: "What may be done: `CREATE`, `READ`, `UPDATE`, `DELETE`."},
				"resources": schema.SetAttribute{ElementType: types.Int64Type, Computed: true, MarkdownDescription: "Numbers of the tags an object must carry one of. Null when no tags are named."},
			}},
		},
		"type":        schema.StringAttribute{Computed: true, MarkdownDescription: "`custom` for a role made in this account, `default` for one Contabo provides."},
		"tenant_id":   schema.StringAttribute{Computed: true, MarkdownDescription: accountTenantText},
		"customer_id": schema.StringAttribute{Computed: true, MarkdownDescription: accountCustomerText},
	}
}

type roleDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*roleDataSource)(nil)

func newRoleDataSource() datasource.DataSource { return &roleDataSource{} }

func (d *roleDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_role"
}

func (d *roleDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "One role, found by its id. To find a role by name, use `contabo_roles`.",
		Attributes:          roleAttributes(true),
	}
}

func (d *roleDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config roleModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	role, err := readRole(ctx, d.client, config.ID.ValueInt64())
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the role", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &role)...)
}

type rolesDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*rolesDataSource)(nil)

func newRolesDataSource() datasource.DataSource { return &rolesDataSource{} }

type rolesModel struct {
	Name    types.String `tfsdk:"name"`
	APIName types.String `tfsdk:"api_name"`
	TagName types.String `tfsdk:"tag_name"`
	Type    types.String `tfsdk:"type"`
	Roles   []roleModel  `tfsdk:"roles"`
}

func (d *rolesDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_roles"
}

func (d *rolesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "All roles of the account, those Contabo provides included, or those that match every filter given.",
		Attributes: map[string]schema.Attribute{
			"name":     schema.StringAttribute{Optional: true, MarkdownDescription: "Only roles with this name. Contabo does not say whether a part of the name is enough."},
			"api_name": schema.StringAttribute{Optional: true, MarkdownDescription: "Only roles with a permission for this part of the API, for example `/v1/compute/instances`."},
			"tag_name": schema.StringAttribute{Optional: true, MarkdownDescription: "Only roles with a permission limited to the tag of this name."},
			"type": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "`custom` for roles made in this account, `default` for those Contabo provides.",
				Validators:          []validator.String{stringvalidator.OneOf("custom", "default")},
			},
			"roles": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The roles found, in the order Contabo returns them.",
				NestedObject:        schema.NestedAttributeObject{Attributes: roleAttributes(false)},
			},
		},
	}
}

func (d *rolesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state rolesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	roles, err := contabo.All(func(page, size *int64) ([]contabo.RoleResponse, contabo.PaginationMeta, error) {
		reply, err := d.client.RetrieveRoleListWithResponse(ctx, &contabo.RetrieveRoleListParams{
			Page: page, Size: size,
			Name:    state.Name.ValueStringPointer(),
			ApiName: state.APIName.ValueStringPointer(),
			TagName: state.TagName.ValueStringPointer(),
			Type:    state.Type.ValueStringPointer(),
		})
		if err != nil {
			return nil, contabo.PaginationMeta{}, err
		}
		if reply.JSON200 == nil {
			return nil, contabo.PaginationMeta{}, errNoData
		}
		return reply.JSON200.Data, reply.JSON200.UnderscorePagination, nil
	})
	if err != nil {
		apiFailure(&resp.Diagnostics, "list the roles", err)
		return
	}

	state.Roles = make([]roleModel, 0, len(roles))
	for _, role := range roles {
		state.Roles = append(state.Roles, roleFromAPI(role))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
