package provider

import (
	"context"
	"regexp"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type privateNetworkResource struct{ resourceClient }

var (
	_ resource.ResourceWithConfigure   = (*privateNetworkResource)(nil)
	_ resource.ResourceWithImportState = (*privateNetworkResource)(nil)
)

func newPrivateNetworkResource() resource.Resource { return &privateNetworkResource{} }

func (r *privateNetworkResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "contabo_private_network"
}

func (r *privateNetworkResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	fixed := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	resp.Schema = schema.Schema{
		MarkdownDescription: "A private network between servers of one region. Traffic in it stays inside the data " +
			"centre. Contabo picks the address range. Servers are added with `contabo_private_network_assignment`, and " +
			"each of them needs a paid add-on.\n\n" +
			"**Destroying the network takes every server out of it**, also those that were added outside OpenTofu.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Number Contabo gave the network.",
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Name, up to 255 letters, digits, colons, dashes and underscores.",
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, 255),
					stringvalidator.RegexMatches(regexp.MustCompile(`^[\p{L}\p{N}:_-]*$`), "may only contain letters, digits, colons, dashes and underscores"),
				},
			},
			"description": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(""),
				MarkdownDescription: "What the network is for, up to 255 characters.",
				Validators:          []validator.String{stringvalidator.LengthAtMost(255)},
			},
			"region": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Default:  stringdefault.StaticString("EU"),
				MarkdownDescription: "Region the network is in, for example `EU`, which is the default. Contabo cannot move a " +
					"network: changing this deletes it and makes a new one.",
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"region_name": schema.StringAttribute{Computed: true, PlanModifiers: fixed, MarkdownDescription: "Region in words."},
			"data_center": schema.StringAttribute{Computed: true, PlanModifiers: fixed, MarkdownDescription: "Data centre the network is in."},
			"cidr":        schema.StringAttribute{Computed: true, PlanModifiers: fixed, MarkdownDescription: "Address range Contabo picked, for example `10.0.0.0/22`."},
			"available_ips": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Number of addresses in the network that servers can get.",
			},
			"created_date": schema.StringAttribute{Computed: true, PlanModifiers: fixed, MarkdownDescription: "When the network was made."},
			"tenant_id":    schema.StringAttribute{Computed: true, PlanModifiers: fixed, MarkdownDescription: "Contabo's branch the account belongs to, for example `DE`."},
			"customer_id":  schema.StringAttribute{Computed: true, PlanModifiers: fixed, MarkdownDescription: "Customer number of the account."},
		},
	}
}

func (r *privateNetworkResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan privateNetworkModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body := contabo.CreatePrivateNetworkRequest{Name: plan.Name.ValueString(), Region: plan.Region.ValueStringPointer()}
	if description := plan.Description.ValueString(); description != "" {
		body.Description = &description
	}
	reply, err := r.client.CreatePrivateNetworkWithResponse(ctx, &contabo.CreatePrivateNetworkParams{}, body)
	if err != nil {
		apiFailure(&resp.Diagnostics, "create the private network", err)
		return
	}
	created, err := made(reply, reply.JSON201, func(e *contabo.CreatePrivateNetworkResponse) []contabo.PrivateNetworkResponse { return e.Data })
	if err != nil {
		apiFailure(&resp.Diagnostics, "create the private network", err)
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), created.PrivateNetworkId)...)

	network, err := fetchPrivateNetwork(ctx, r.client, created.PrivateNetworkId)
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the private network after creating it", err)
		return
	}
	state := privateNetworkFromAPI(network)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *privateNetworkResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state privateNetworkModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	network, err := fetchPrivateNetwork(ctx, r.client, state.ID.ValueInt64())
	if contabo.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the private network", err)
		return
	}
	current := privateNetworkFromAPI(network)
	resp.Diagnostics.Append(resp.State.Set(ctx, &current)...)
}

func (r *privateNetworkResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state privateNetworkModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueInt64()

	body := contabo.PatchPrivateNetworkRequest{
		Name:        plan.Name.ValueStringPointer(),
		Description: plan.Description.ValueStringPointer(),
	}
	if _, err := r.client.PatchPrivateNetworkWithResponse(ctx, id, &contabo.PatchPrivateNetworkParams{}, body); err != nil {
		apiFailure(&resp.Diagnostics, "change the private network", err)
		return
	}

	network, err := fetchPrivateNetwork(ctx, r.client, id)
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the private network after changing it", err)
		return
	}
	current := privateNetworkFromAPI(network)
	resp.Diagnostics.Append(resp.State.Set(ctx, &current)...)
}

func (r *privateNetworkResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state privateNetworkModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := r.client.DeletePrivateNetworkWithResponse(ctx, state.ID.ValueInt64(), &contabo.DeletePrivateNetworkParams{})
	if err != nil && !contabo.IsNotFound(err) {
		apiFailure(&resp.Diagnostics, "delete the private network", err)
	}
}

func (r *privateNetworkResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, err := strconv.ParseInt(req.ID, 10, 64)
	if err != nil {
		resp.Diagnostics.AddError("Not a private network id",
			"A private network is imported by its number, for example `tofu import contabo_private_network.backend 12345`.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), types.Int64Value(id))...)
}
