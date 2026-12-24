package provider

import (
	"context"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type roleResource struct{ resourceClient }

var (
	_ resource.ResourceWithConfigure      = (*roleResource)(nil)
	_ resource.ResourceWithImportState    = (*roleResource)(nil)
	_ resource.ResourceWithValidateConfig = (*roleResource)(nil)
)

func newRoleResource() resource.Resource { return &roleResource{} }

// ValidateConfig refuses the two ways of naming tags that Contabo does not
// keep as written (both seen on the real API). A role for all
// objects that names tags is refused with 400. In a role where some
// permissions name tags and others none, those without come back with the
// tags of another permission, so the plan would never match what was applied.
func (r *roleResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var all types.Bool
	var permissions types.Set
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("access_all_resources"), &all)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("permissions"), &permissions)...)
	if resp.Diagnostics.HasError() || all.IsUnknown() || permissions.IsUnknown() || permissions.IsNull() {
		return
	}
	tagged, untagged := 0, 0
	for _, element := range permissions.Elements() {
		permission, ok := element.(types.Object)
		if !ok || permission.IsUnknown() {
			return
		}
		switch resources := permission.Attributes()["resources"]; {
		case resources == nil || resources.IsUnknown():
			return
		case resources.IsNull():
			untagged++
		default:
			tagged++
		}
	}
	switch {
	case all.ValueBool() && tagged > 0:
		resp.Diagnostics.AddAttributeError(path.Root("permissions"), "Tags in a role for all objects",
			"With access_all_resources = true Contabo refuses a role whose permissions name tags in resources. "+
				"Remove resources from every permission, or set access_all_resources to false.")
	case !all.ValueBool() && tagged > 0 && untagged > 0:
		resp.Diagnostics.AddAttributeError(path.Root("permissions"), "Some permissions name tags and others none",
			"Contabo gives a permission without resources the tags of another permission of the same role, so "+
				"it would not stay as written. Name the tags in resources of every permission, or of none.")
	}
}

func (r *roleResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "contabo_role"
}

func (r *roleResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keepString := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	noPermissions := types.SetValueMust(types.ObjectType{AttrTypes: map[string]attr.Type{
		"api_name":  types.StringType,
		"actions":   types.SetType{ElemType: types.StringType},
		"resources": types.SetType{ElemType: types.Int64Type},
	}}, nil)

	resp.Schema = schema.Schema{
		MarkdownDescription: "A role: a named set of permissions that is given to users through `roles` of `contabo_user`.\n\n" +
			"Contabo refuses to delete a role that a user still has, so take it away from its users first. " +
			"The roles Contabo itself provides (`type` is `default`) can be neither changed nor deleted.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Number Contabo gave the role.",
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Name, up to 255 characters.",
				Validators:          []validator.String{stringvalidator.LengthBetween(1, 255)},
			},
			"admin": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(false),
				MarkdownDescription: "**`true` allows everything** in the account, whatever `permissions` and " +
					"`access_all_resources` say. `false` when left out.",
			},
			"access_all_resources": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(false),
				MarkdownDescription: "`true` lets the permissions apply to every object in the account; no permission may " +
					"then name tags in `resources`. `false` when left out.",
			},
			"permissions": schema.SetNestedAttribute{
				Optional:            true,
				Computed:            true,
				Default:             setdefault.StaticValue(noPermissions),
				MarkdownDescription: "What the role allows, one entry per part of the API. When left out, the role has no permissions.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"api_name": schema.StringAttribute{
						Required: true,
						MarkdownDescription: "Part of the API, in Contabo's spelling: `/v1/compute/instances` for the list of " +
							"servers and ordering one, `/v1/compute/instances/:instanceId` for one server. The data source " +
							"`contabo_api_permissions` lists all of them with the actions each one knows; Contabo refuses " +
							"an action the part does not know.",
						Validators: []validator.String{stringvalidator.LengthBetween(1, 255)},
					},
					"actions": schema.SetAttribute{
						ElementType:         types.StringType,
						Required:            true,
						MarkdownDescription: "What may be done: `CREATE`, `READ`, `UPDATE` and `DELETE`.",
						Validators: []validator.Set{
							setvalidator.SizeAtLeast(1),
							setvalidator.ValueStringsAre(stringvalidator.OneOf("CREATE", "READ", "UPDATE", "DELETE")),
						},
					},
					"resources": schema.SetAttribute{
						ElementType: types.Int64Type,
						Optional:    true,
						MarkdownDescription: "Numbers of tags. The permission then covers only objects that carry one of these " +
							"tags; a tag no object carries allows nothing. Leave it out, rather than empty, to name no tags. " +
							"Either every permission of a role names tags or none does: Contabo gives a permission without " +
							"tags those of another. To cover all objects, set `access_all_resources`.",
						Validators: []validator.Set{
							setvalidator.SizeAtLeast(1),
							setvalidator.ValueInt64sAre(int64validator.AtLeast(1)),
						},
					},
				}},
			},
			"type": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "`custom` for a role made in this account, `default` for one Contabo provides.",
				PlanModifiers:       keepString,
			},
			"tenant_id":   schema.StringAttribute{Computed: true, MarkdownDescription: accountTenantText, PlanModifiers: keepString},
			"customer_id": schema.StringAttribute{Computed: true, MarkdownDescription: accountCustomerText, PlanModifiers: keepString},
		},
	}
}

func (r *roleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan roleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	permissions, diags := plan.permissionsForAPI(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	reply, err := r.client.CreateRoleWithResponse(ctx, &contabo.CreateRoleParams{}, contabo.CreateRoleRequest{
		Name:               plan.Name.ValueString(),
		Admin:              plan.Admin.ValueBool(),
		AccessAllResources: plan.AccessAllResources.ValueBool(),
		Permissions:        permissions,
	})
	if err != nil {
		apiFailure(&resp.Diagnostics, "create the role", err)
		return
	}
	created, err := made(reply, reply.JSON201, func(e *contabo.CreateRoleResponse) []contabo.CreateRoleResponseData { return e.Data })
	if err != nil {
		apiFailure(&resp.Diagnostics, "create the role", err)
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), created.RoleId)...)

	state, err := readRole(ctx, r.client, created.RoleId)
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the role after creating it", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *roleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state roleModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	current, err := readRole(ctx, r.client, state.ID.ValueInt64())
	if contabo.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the role", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &current)...)
}

func (r *roleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state roleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	permissions, diags := plan.permissionsForAPI(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueInt64()

	_, err := r.client.UpdateRoleWithResponse(ctx, id, &contabo.UpdateRoleParams{}, contabo.UpdateRoleRequest{
		Name:               plan.Name.ValueString(),
		Admin:              plan.Admin.ValueBool(),
		AccessAllResources: plan.AccessAllResources.ValueBool(),
		Permissions:        permissions,
	})
	if err != nil {
		apiFailure(&resp.Diagnostics, "change the role", err)
		return
	}
	current, err := readRole(ctx, r.client, id)
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the role after changing it", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &current)...)
}

func (r *roleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state roleModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := r.client.DeleteRoleWithResponse(ctx, state.ID.ValueInt64(), &contabo.DeleteRoleParams{})
	if err != nil && !contabo.IsNotFound(err) {
		apiFailure(&resp.Diagnostics, "delete the role", err)
	}
}

func (r *roleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, err := strconv.ParseInt(req.ID, 10, 64)
	if err != nil {
		resp.Diagnostics.AddError("Not a role id", "A role is imported by its number, for example `tofu import contabo_role.operators 12345`.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}
