package provider

import (
	"context"
	"errors"
	"maps"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type dnsRecordModel struct {
	ZoneName   types.String `tfsdk:"zone_name"`
	TenantID   types.String `tfsdk:"tenant_id"`
	CustomerID types.String `tfsdk:"customer_id"`
	dnsRecordFields
}

type dnsRecordResource struct{ resourceClient }

var (
	_ resource.ResourceWithConfigure      = (*dnsRecordResource)(nil)
	_ resource.ResourceWithImportState    = (*dnsRecordResource)(nil)
	_ resource.ResourceWithValidateConfig = (*dnsRecordResource)(nil)
)

func newDNSRecordResource() resource.Resource { return &dnsRecordResource{} }

func (r *dnsRecordResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "contabo_dns_record"
}

func (r *dnsRecordResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attributes := map[string]schema.Attribute{
		"zone_name": schema.StringAttribute{
			Required: true,
			MarkdownDescription: "Name of the zone the record is in, for example `example.com`. Changing it deletes the record and makes a new one. " +
				"Taken from a `contabo_dns_zone` resource, as in `contabo_dns_zone.main.zone_name`, it makes OpenTofu destroy the record before the zone.",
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
	}
	maps.Copy(attributes, dnsRecordAttributes(false))
	resp.Schema = schema.Schema{
		MarkdownDescription: "One record of a DNS zone. Several records may share a name and type, as the `MX` records of a " +
			"domain do. For many records of one zone, `contabo_dns_records` needs fewer calls. Manage each record in " +
			"one of the two, never in both.",
		Attributes: attributes,
	}
}

func (r *dnsRecordResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config dnsRecordModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if !resp.Diagnostics.HasError() {
		checkDNSRecord(path.Empty(), config.dnsRecordFields, &resp.Diagnostics)
	}
}

var errDNSRecordGone = errors.New("the zone has no such record")

// read returns the record as Contabo has it now, or errDNSRecordGone.
func (r *dnsRecordResource) read(ctx context.Context, known dnsRecordModel) (dnsRecordModel, error) {
	zone := known.ZoneName.ValueString()
	records, err := dnsRecordsByID(ctx, r.client, zone)
	if err != nil {
		return known, err
	}
	record, ok := records[known.ID.ValueInt64()]
	if !ok {
		return known, errDNSRecordGone
	}
	return dnsRecordModel{
		ZoneName:        known.ZoneName,
		TenantID:        types.StringValue(record.TenantId),
		CustomerID:      types.StringValue(record.CustomerId),
		dnsRecordFields: known.refreshed(zone, record),
	}, nil
}

func (r *dnsRecordResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan dnsRecordModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := createDNSRecord(ctx, r.client, plan.ZoneName.ValueString(), plan.dnsRecordFields)
	if err != nil {
		apiFailure(&resp.Diagnostics, "create the DNS record", err)
		return
	}
	// The zone is saved with the id: without it the record could not be
	// found again after a failed read.
	plan.ID = types.Int64Value(id)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), plan.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("zone_name"), plan.ZoneName)...)

	state, err := r.read(ctx, plan)
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the DNS record after creating it", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *dnsRecordResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state dnsRecordModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	current, err := r.read(ctx, state)
	if contabo.IsNotFound(err) || errors.Is(err, errDNSRecordGone) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the DNS record", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &current)...)
}

func (r *dnsRecordResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state dnsRecordModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := updateDNSRecord(ctx, r.client, state.ZoneName.ValueString(), state.dnsRecordFields, plan.dnsRecordFields); err != nil {
		apiFailure(&resp.Diagnostics, "change the DNS record", err)
		return
	}
	plan.ID = state.ID
	current, err := r.read(ctx, plan)
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the DNS record after changing it", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &current)...)
}

func (r *dnsRecordResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state dnsRecordModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := r.client.DeleteDnsZoneRecordWithResponse(ctx, state.ZoneName.ValueString(), state.ID.ValueInt64(), &contabo.DeleteDnsZoneRecordParams{})
	if err != nil && !contabo.IsNotFound(err) {
		apiFailure(&resp.Diagnostics, "delete the DNS record", err)
	}
}

func (r *dnsRecordResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	zone, number, _ := strings.Cut(req.ID, "/")
	id, err := strconv.ParseInt(number, 10, 64)
	if err != nil || zone == "" {
		resp.Diagnostics.AddError("Not a DNS record id",
			"A DNS record is imported by its zone and its number, for example `tofu import contabo_dns_record.www example.com/12345`. "+
				"The data source `contabo_dns_records` lists the numbers.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("zone_name"), zone)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}
