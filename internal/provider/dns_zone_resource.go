package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type dnsZoneResourceModel struct {
	dnsZoneModel
	ForceDestroy types.Bool `tfsdk:"force_destroy"`
}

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
			"**A zone that still has records is not destroyed** unless `force_destroy` is `true`; the error says how many " +
			"records are left. Records managed by `contabo_dns_record` or `contabo_dns_records` are destroyed before the " +
			"zone if they take their `zone_name` from this resource, as in `contabo_dns_zone.main.zone_name`, and then need " +
			"no `force_destroy`.\n\n" +
			"Contabo cannot change a zone, so another name means a new zone. That destroys the old one, under the same rules.",
		Attributes: map[string]schema.Attribute{
			"zone_name": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "Domain name of the zone, in lower case and without a dot at the end, for example " +
					"`example.com`. Changing it destroys the zone and makes a new one, which fails while the old " +
					"zone has records and `force_destroy` is not in effect.",
				Validators:    dnsZoneNameValidators(),
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			// Without a default, so that a zone from a state older than this
			// argument, or from an import, has nothing to change.
			"force_destroy": schema.BoolAttribute{
				Optional: true,
				MarkdownDescription: "Whether destroying the zone first **deletes every record in it**, including records made in " +
					"the customer panel. `false` when left out. Run `tofu apply` after setting it and before destroying, " +
					"renaming or removing the zone: OpenTofu reads it from its state then, not from the configuration, so a " +
					"value that has not been applied has no effect. If Contabo refuses to delete a record and then the zone, the " +
					"error names that record; the other records are gone by then.",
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
	var plan dnsZoneResourceModel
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
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("force_destroy"), plan.ForceDestroy)...)

	zone, err := readDNSZone(ctx, r.client, name)
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the DNS zone after creating it", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &dnsZoneResourceModel{dnsZoneModel: zone, ForceDestroy: plan.ForceDestroy})...)
}

func (r *dnsZoneResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state dnsZoneResourceModel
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
	resp.Diagnostics.Append(resp.State.Set(ctx, &dnsZoneResourceModel{dnsZoneModel: current, ForceDestroy: state.ForceDestroy})...)
}

// Update stores force_destroy, the only argument that does not replace the zone.
// Contabo knows nothing of it.
func (r *dnsZoneResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state dnsZoneResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("force_destroy"), &state.ForceDestroy)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *dnsZoneResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state dnsZoneResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	zone, force := state.ZoneName.ValueString(), state.ForceDestroy.ValueBool()

	records, err := listDNSRecords(ctx, r.client, zone, nil)
	if contabo.IsNotFound(err) {
		return
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "list the records of the DNS zone before deleting it", err)
		return
	}
	var kept map[int64]error
	if force {
		if kept, err = r.deleteRecords(ctx, zone, records); err != nil {
			apiFailure(&resp.Diagnostics, "delete the records of the DNS zone", err)
			return
		}
	} else if slices.ContainsFunc(records, madeByUser) {
		// Contabo was seen to refuse this too, but does not promise to.
		resp.Diagnostics.AddError("Could not delete the DNS zone", zoneNotEmpty(zone, len(records))+" Nothing was deleted.\n\n"+howToEmptyZone)
		return
	}

	_, err = r.client.DeleteDnsZoneWithResponse(ctx, zone, &contabo.DeleteDnsZoneParams{})
	if err == nil || contabo.IsNotFound(err) {
		return
	}
	var refused *contabo.APIError
	if errors.As(err, &refused) && refused.StatusCode == http.StatusUnprocessableEntity {
		left, listErr := listDNSRecords(ctx, r.client, zone, nil)
		if listErr == nil && len(left) > 0 {
			resp.Diagnostics.AddError("Could not delete the DNS zone", refusedZone(zone, left, kept, force, err))
			return
		}
	}
	apiFailure(&resp.Diagnostics, "delete the DNS zone", err)
}

// deleteRecords goes on when Contabo refuses to delete a record and returns the
// refusals by the id of the record: Contabo may keep records of its own that do
// not stand in the way of deleting the zone. Any other failure ends it.
func (r *dnsZoneResource) deleteRecords(ctx context.Context, zone string, records []contabo.DnsZoneRecordResponse) (map[int64]error, error) {
	kept := map[int64]error{}
	for _, record := range records {
		id := int64(record.RecordId)
		_, err := r.client.DeleteDnsZoneRecordWithResponse(ctx, zone, id, &contabo.DeleteDnsZoneRecordParams{})
		if err == nil || contabo.IsNotFound(err) {
			continue
		}
		var refused *contabo.APIError
		if !errors.As(err, &refused) || refused.LeavesOpen() || refused.StatusCode == http.StatusTooManyRequests {
			return nil, fmt.Errorf("record %s: %w", describedRecord(record), err)
		}
		kept[id] = err
	}
	return kept, nil
}

// madeByUser reports whether a record can have been made by a user of the API. Of
// the other types, such as NS, it is not known whether Contabo lists its own in a
// new zone and whether it deletes a zone that has only those. A zone must not
// become impossible to destroy because of them, so Contabo is asked.
func madeByUser(record contabo.DnsZoneRecordResponse) bool {
	return slices.Contains(dnsRecordTypes, record.Type)
}

const howToEmptyZone = "Delete the records first, or let the provider delete them: set `force_destroy = true` on the zone, run " +
	"`tofu apply`, and only then destroy, rename or remove the zone. OpenTofu reads the setting from its state, so it has " +
	"no effect before it has been applied."

func zoneNotEmpty(zone string, n int) string {
	if n == 1 {
		return fmt.Sprintf("The zone %s still has 1 record.", zone)
	}
	return fmt.Sprintf("The zone %s still has %d records.", zone, n)
}

func describedRecord(record contabo.DnsZoneRecordResponse) string {
	return fmt.Sprintf("%s %s (%d)", record.Name, record.Type, int64(record.RecordId))
}

func refusedZone(zone string, left []contabo.DnsZoneRecordResponse, kept map[int64]error, force bool, err error) string {
	text := zoneNotEmpty(zone, len(left)) + " " + err.Error() + "."
	if !force {
		return text + "\n\n" + howToEmptyZone
	}
	text += "\n\nLeft although `force_destroy` is set:"
	for _, record := range left {
		text += "\n- " + describedRecord(record)
		if why := kept[int64(record.RecordId)]; why != nil {
			text += ": " + why.Error()
		} else {
			text += ": added in the meantime, or still listed after its deletion"
		}
	}
	return text
}

func (r *dnsZoneResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("zone_name"), req, resp)
}
