package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type dnsZoneResource struct{ resourceClient }

var (
	_ resource.ResourceWithConfigure   = (*dnsZoneResource)(nil)
	_ resource.ResourceWithImportState = (*dnsZoneResource)(nil)
)

func newDNSZoneResource() resource.Resource { return &dnsZoneResource{} }

func (r *dnsZoneResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "contabo_dns_zone"
}

func (r *dnsZoneResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A DNS zone on Contabo's name servers. It answers on the internet only once the domain's " +
			"registration names those servers.\n\n" +
			"**Destroying the zone destroys every record in it**, including records made in the customer panel. " +
			"Contabo cannot change a zone, so another name means a new zone.",
		Attributes: map[string]schema.Attribute{
			"zone_name": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "Domain name of the zone, in lower case and without a dot at the end, for example " +
					"`example.com`. Changing it destroys the zone with all its records and makes a new one.",
				Validators:    dnsZoneNameValidators(),
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"tenant_id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Contabo's branch the account belongs to, for example `DE`.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"customer_id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Customer number of the account.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *dnsZoneResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan dnsZoneModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	name := plan.ZoneName.ValueString()
	if _, err := r.client.CreateDnsZoneWithResponse(ctx, &contabo.CreateDnsZoneParams{}, contabo.CreateDnsZoneRequest{ZoneName: name}); err != nil {
		apiFailure(&resp.Diagnostics, "create the DNS zone", err)
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("zone_name"), name)...)

	state, err := readDNSZone(ctx, r.client, name)
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the DNS zone after creating it", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *dnsZoneResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state dnsZoneModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	current, err := readDNSZone(ctx, r.client, state.ZoneName.ValueString())
	if contabo.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the DNS zone", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &current)...)
}

// Update is never reached: the only attribute a user can set replaces the zone.
func (r *dnsZoneResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("A DNS zone cannot be changed", "This is a fault in the provider; please report it.")
}

func (r *dnsZoneResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state dnsZoneModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := r.client.DeleteDnsZoneWithResponse(ctx, state.ZoneName.ValueString(), &contabo.DeleteDnsZoneParams{})
	if err != nil && !contabo.IsNotFound(err) {
		apiFailure(&resp.Diagnostics, "delete the DNS zone", err)
	}
}

func (r *dnsZoneResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("zone_name"), req, resp)
}
