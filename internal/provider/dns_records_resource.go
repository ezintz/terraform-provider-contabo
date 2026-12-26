package provider

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type dnsRecordsModel struct {
	ZoneName types.String               `tfsdk:"zone_name"`
	Records  map[string]dnsRecordFields `tfsdk:"records"`
}

type dnsRecordsResource struct{ resourceClient }

var (
	_ resource.ResourceWithConfigure   = (*dnsRecordsResource)(nil)
	_ resource.ResourceWithImportState = (*dnsRecordsResource)(nil)
)

func newDNSRecordsResource() resource.Resource { return &dnsRecordsResource{} }

func (r *dnsRecordsResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "contabo_dns_records"
}

func (r *dnsRecordsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Several records of one DNS zone, read together and deleted in one call. It owns the records " +
			"listed in it and no others: records made elsewhere are neither shown nor touched. Manage each record " +
			"either here or in `contabo_dns_record`, never in both.",
		Attributes: map[string]schema.Attribute{
			"zone_name": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "Name of the zone the records are in, for example `example.com`. Changing it deletes the records and makes new ones. " +
					"Taken from a `contabo_dns_zone` resource, as in `contabo_dns_zone.main.zone_name`, it makes OpenTofu destroy the records before the zone.",
				Validators:    dnsZoneNameValidators(),
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"records": schema.MapNestedAttribute{
				Required: true,
				MarkdownDescription: "The records, each under a key of your choice. The key only tells OpenTofu which record " +
					"is which and is not sent to Contabo; another key means another record.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: dnsRecordAttributes(true),
					Validators: []validator.Object{dnsRecordValidator{}},
				},
			},
		},
	}
}

// refresh returns the known records as Contabo has them now, without those
// that are gone.
func (r *dnsRecordsResource) refresh(ctx context.Context, known dnsRecordsModel) (dnsRecordsModel, error) {
	zone := known.ZoneName.ValueString()
	byID, err := dnsRecordsByID(ctx, r.client, zone)
	if err != nil {
		return known, err
	}
	current := dnsRecordsModel{ZoneName: known.ZoneName, Records: map[string]dnsRecordFields{}}
	for key, record := range known.Records {
		if now, ok := byID[record.ID.ValueInt64()]; ok {
			current.Records[key] = record.refreshed(zone, now)
		}
	}
	return current, nil
}

// remove deletes the records under the given keys from Contabo and from
// owned. Those Contabo could not delete stay in owned.
func (r *dnsRecordsResource) remove(ctx context.Context, zone string, owned map[string]dnsRecordFields, keys []string) error {
	if len(keys) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(keys))
	for _, key := range keys {
		ids = append(ids, owned[key].ID.ValueInt64())
	}
	reply, err := r.client.BulkDeleteDnsZoneRecordsWithResponse(ctx, zone, &contabo.BulkDeleteDnsZoneRecordsParams{},
		contabo.BulkDeleteDnsZoneRecordsRequest{RecordIds: ids})
	if err != nil && !contabo.IsNotFound(err) && !inconclusiveAnswer(err) {
		return err
	}
	confirmed := err == nil && reply.JSON200 != nil && len(reply.JSON200.Data) > 0
	if confirmed {
		for _, result := range reply.JSON200.Data {
			confirmed = confirmed && len(result.FailedIds) == 0
		}
	}
	if confirmed {
		for _, key := range keys {
			delete(owned, key)
		}
		return nil
	}

	// Contabo does not say whether a record that was already gone counts as
	// failed, so what is left in the zone decides.
	left, listErr := dnsRecordsByID(ctx, r.client, zone)
	if listErr != nil && !contabo.IsNotFound(listErr) {
		return listErr
	}
	var stuck []string
	for _, key := range keys {
		id := owned[key].ID.ValueInt64()
		if _, exists := left[id]; exists {
			stuck = append(stuck, fmt.Sprintf("%s (%d)", key, id))
			continue
		}
		delete(owned, key)
	}
	if len(stuck) > 0 {
		failure := fmt.Errorf("contabo left these records in the zone %s: %s", zone, strings.Join(stuck, ", "))
		if inconclusiveAnswer(err) {
			failure = fmt.Errorf("%w; %w", failure, err)
		}
		return failure
	}
	return nil
}

// reach brings the zone from owned to wanted. owned is kept up to date after
// every call, so that the caller can save what was done before a failure.
func (r *dnsRecordsResource) reach(ctx context.Context, zone string, owned, wanted map[string]dnsRecordFields) error {
	var obsolete []string
	for _, key := range slices.Sorted(maps.Keys(owned)) {
		want, ok := wanted[key]
		if !ok || !sameRecordName(zone, owned[key].Name.ValueString(), want.Name.ValueString()) {
			obsolete = append(obsolete, key)
		}
	}
	// Old records go first: a CNAME cannot be added beside another record of
	// the same name.
	if err := r.remove(ctx, zone, owned, obsolete); err != nil {
		return err
	}

	keys := slices.Sorted(maps.Keys(wanted))
	for _, key := range keys {
		want := wanted[key]
		have, ok := owned[key]
		if !ok {
			continue
		}
		want.ID = have.ID
		// Another spelling of the name is not worth a call.
		respelled := have
		respelled.Name = want.Name
		if respelled != want {
			if err := updateDNSRecord(ctx, r.client, zone, have, want); err != nil {
				return fmt.Errorf("record %q: %w", key, err)
			}
		}
		owned[key] = want
	}
	for _, key := range keys {
		if _, ok := owned[key]; ok {
			continue
		}
		want := wanted[key]
		id, err := createDNSRecord(ctx, r.client, zone, want)
		if err != nil {
			return fmt.Errorf("record %q: %w", key, err)
		}
		want.ID = types.Int64Value(id)
		owned[key] = want
	}
	return nil
}

func (r *dnsRecordsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan dnsRecordsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state := dnsRecordsModel{ZoneName: plan.ZoneName, Records: map[string]dnsRecordFields{}}
	err := r.reach(ctx, plan.ZoneName.ValueString(), state.Records, plan.Records)
	// What was made before a failure has to be known. If nothing was, there is
	// nothing to replace either, and the next plan creates the set.
	if err == nil || len(state.Records) > 0 {
		resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "create the DNS records", err)
		return
	}
	current, err := r.refresh(ctx, state)
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the DNS records after creating them", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &current)...)
}

func (r *dnsRecordsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state dnsRecordsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	current, err := r.refresh(ctx, state)
	if contabo.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the DNS records", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &current)...)
}

func (r *dnsRecordsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state dnsRecordsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.reach(ctx, state.ZoneName.ValueString(), state.Records, plan.Records)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	if err != nil {
		apiFailure(&resp.Diagnostics, "change the DNS records", err)
		return
	}
	current, err := r.refresh(ctx, state)
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the DNS records after changing them", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &current)...)
}

func (r *dnsRecordsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state dnsRecordsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	keys := slices.Sorted(maps.Keys(state.Records))
	if err := r.remove(ctx, state.ZoneName.ValueString(), state.Records, keys); err != nil {
		resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
		apiFailure(&resp.Diagnostics, "delete the DNS records", err)
	}
}

func (r *dnsRecordsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	// Every record is named with its key, instead of taking all of the zone:
	// what is imported is owned, and deleted when it is not in the
	// configuration.
	zone, list, _ := strings.Cut(req.ID, "/")
	records := map[string]dnsRecordFields{}
	valid := zone != "" && list != ""
	for _, item := range strings.Split(list, ",") {
		key, number, _ := strings.Cut(item, "=")
		id, err := strconv.ParseInt(number, 10, 64)
		if _, twice := records[key]; err != nil || key == "" || twice {
			valid = false
			break
		}
		records[key] = dnsRecordFields{ID: types.Int64Value(id)}
	}
	if !valid {
		resp.Diagnostics.AddError("Not a list of DNS records",
			"The records are imported by their zone, then each key with the number of its record, for example "+
				"`tofu import contabo_dns_records.mail example.com/mx=12345,spf=12346`. "+
				"The data source `contabo_dns_records` lists the numbers.")
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &dnsRecordsModel{ZoneName: types.StringValue(zone), Records: records})...)
}
