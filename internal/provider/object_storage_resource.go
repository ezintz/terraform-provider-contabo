package provider

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/float64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

const objectStorageLimit = time.Hour

type objectStorageResource struct{ objectStorageResourceClient }

var (
	_ resource.ResourceWithConfigure   = (*objectStorageResource)(nil)
	_ resource.ResourceWithImportState = (*objectStorageResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*objectStorageResource)(nil)
)

func newObjectStorageResource() resource.Resource { return &objectStorageResource{} }

type objectStorageResourceModel struct {
	objectStorageModel
	Region                  types.String                  `tfsdk:"region"`
	TotalPurchasedSpaceTB   types.Float64                 `tfsdk:"total_purchased_space_tb"`
	CurrentPurchasedSpaceTB types.Float64                 `tfsdk:"current_purchased_space_tb"`
	AutoScaling             *objectStorageAutoScalingPlan `tfsdk:"auto_scaling"`
	AutoScalingErrorMessage types.String                  `tfsdk:"auto_scaling_error_message"`
	Timeouts                timeouts.Value                `tfsdk:"timeouts"`
}

type objectStorageAutoScalingPlan struct {
	State       types.String  `tfsdk:"state"`
	SizeLimitTB types.Float64 `tfsdk:"size_limit_tb"`
}

// wanted is the setting to send. No block means no automatic growth, because
// removing the block must stop the purchases.
func (a *objectStorageAutoScalingPlan) wanted() (state string, limit float64) {
	if a == nil {
		return string(contabo.AutoScalingTypeRequestStateDisabled), 0
	}
	return a.State.ValueString(), a.SizeLimitTB.ValueFloat64()
}

func (r *objectStorageResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "contabo_object_storage"
}

func (r *objectStorageResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	fixed := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	resp.Schema = schema.Schema{
		MarkdownDescription: "An object storage that speaks the S3 protocol.\n\n" +
			"**Creating it places an order that Contabo bills.** Contabo sells one object storage per region and account. " +
			"Creating waits until the storage can be used.\n\n" +
			"**Destroying it cancels it.** Contabo cannot delete an object storage: it stays, and is billed, until the " +
			"end of its term, and its data is lost after that. Until then no new one can be ordered in the same region; " +
			"the cancelled one can be imported again, which does not take back the cancellation. " +
			"`prevent_destroy` guards against doing this by accident.\n\n" +
			"The size can grow but never shrink. The keys to access the storage come from " +
			"`contabo_object_storage_credentials`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Identifier Contabo gave the object storage.",
				PlanModifiers:       fixed,
			},
			"region": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "Region the storage is in: `EU`, `US-central` or `SIN`. " +
					"**Changing it cancels this storage together with its data** and orders an empty one in the other region.",
				Validators:    []validator.String{stringvalidator.OneOf("EU", "US-central", "SIN")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"total_purchased_space_tb": schema.Float64Attribute{
				Required: true,
				MarkdownDescription: "Space to buy, in TB; `0.25` is 250 GB. A larger number buys the difference, which is " +
					"billed. A smaller one is refused, because Contabo cannot shrink a storage. Space bought beyond this " +
					"number, by automatic growth or in the customer panel, is not a difference to the configuration; " +
					"`current_purchased_space_tb` shows it.",
				Validators: []validator.Float64{float64validator.AtLeast(0), float64validator.NoneOf(0)},
			},
			"current_purchased_space_tb": schema.Float64Attribute{
				Computed:            true,
				MarkdownDescription: "Space the storage has now, in TB, including what automatic growth has bought.",
			},
			"display_name": schema.StringAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Name shown in the customer panel, 1 to 255 characters. No two storages may have the " +
					"same. Contabo makes one up if it is left out.",
				Validators:    []validator.String{stringvalidator.LengthBetween(1, 255)},
				PlanModifiers: fixed,
			},
			"auto_scaling": schema.SingleNestedAttribute{
				Optional: true,
				MarkdownDescription: "Automatic growth. **While it is enabled Contabo buys more space by itself, which is " +
					"billed.** Leaving this out switches automatic growth off; space already bought stays.",
				Attributes: map[string]schema.Attribute{
					"state": schema.StringAttribute{
						Required:            true,
						MarkdownDescription: "`enabled` to let Contabo buy space when the storage fills up, `disabled` to stop that.",
						Validators:          []validator.String{stringvalidator.OneOf("enabled", "disabled")},
					},
					"size_limit_tb": schema.Float64Attribute{
						Required: true,
						MarkdownDescription: "Monthly limit in TB up to which Contabo buys space by itself. It caps the extra " +
							"cost: a higher limit allows higher bills.",
						Validators: []validator.Float64{float64validator.AtLeast(0)},
					},
				},
			},
			"auto_scaling_error_message": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Why automatic growth does not work although it is enabled; empty when there is no fault.",
			},
			"region_name": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Full name of the region, for example `European Union`.",
				PlanModifiers:       fixed,
			},
			"data_center": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Data centre the storage is in.",
				PlanModifiers:       fixed,
			},
			"status": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: objectStorageStatusDescription,
			},
			"s3_url": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Address S3 clients connect to, as Contabo gives it, for example `eu1-s3.contabo.com`.",
				PlanModifiers:       fixed,
			},
			"s3_tenant_id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Identifier that is part of the public address of a shared file. Needed for public sharing only.",
				PlanModifiers:       fixed,
			},
			"created_date": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "When the storage was created.",
				PlanModifiers:       fixed,
			},
			"cancel_date": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Day the storage ends, for example `2027-01-31`. Null while it is not cancelled.",
			},
			"tenant_id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Contabo's branch the account belongs to, for example `DE`.",
				PlanModifiers:       fixed,
			},
			"customer_id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Customer number of the account.",
				PlanModifiers:       fixed,
			},
		},
		Blocks: map[string]schema.Block{
			"timeouts": timeouts.Block(ctx, timeouts.Opts{
				Create:            true,
				CreateDescription: "How long to wait for the order to be carried out, for example `30m`. One hour if left out.",
				Update:            true,
				UpdateDescription: "How long to wait for more space or a change of automatic growth, for example `30m`. One hour if left out.",
			}),
		},
	}
}

// ModifyPlan refuses a smaller size. Replacing the storage, the usual answer to
// a change that cannot be made in place, would cancel it with all its data.
func (r *objectStorageResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var had, wants types.Float64
	var region, newRegion types.String
	size := path.Root("total_purchased_space_tb")
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, size, &had)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, size, &wants)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("region"), &region)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("region"), &newRegion)...)
	if resp.Diagnostics.HasError() || !region.Equal(newRegion) {
		return
	}
	refuseSmallerObjectStorage(&resp.Diagnostics, had, wants)
}

func refuseSmallerObjectStorage(diags *diag.Diagnostics, had, wants types.Float64) {
	if had.IsNull() || wants.IsNull() || wants.IsUnknown() || wants.ValueFloat64() >= had.ValueFloat64() {
		return
	}
	diags.AddAttributeError(path.Root("total_purchased_space_tb"), "An object storage cannot shrink",
		fmt.Sprintf("It has %g TB and the configuration asks for %g TB. Contabo can only add space. "+
			"Set total_purchased_space_tb to at least %g.", had.ValueFloat64(), wants.ValueFloat64(), had.ValueFloat64()))
}

func (r *objectStorageResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan objectStorageResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	limit, diags := plan.Timeouts.Create(ctx, objectStorageLimit)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	growth, growthLimit := plan.AutoScaling.wanted()
	body := contabo.CreateObjectStorageRequest{
		Region:                plan.Region.ValueString(),
		TotalPurchasedSpaceTB: plan.TotalPurchasedSpaceTB.ValueFloat64(),
		// Always sent: the description does not say what Contabo does when it
		// is left out, and automatic growth costs money.
		AutoScaling: &contabo.AutoScalingTypeRequest{
			State: contabo.AutoScalingTypeRequestState(growth), SizeLimitTB: growthLimit,
		},
	}
	if !plan.DisplayName.IsUnknown() {
		body.DisplayName = plan.DisplayName.ValueStringPointer()
	}
	reply, err := r.client.CreateObjectStorageWithResponse(ctx, &contabo.CreateObjectStorageParams{}, body)
	var created contabo.CreateObjectStorageResponseData
	if err == nil {
		created, err = one(reply.JSON201, func(e *contabo.CreateObjectStorageResponse) []contabo.CreateObjectStorageResponseData { return e.Data })
	}
	if err != nil {
		var refused *contabo.APIError
		if !errors.As(err, &refused) || refused.StatusCode >= 500 {
			err = fmt.Errorf("%w\n\nContabo may have accepted the order all the same. Look into the customer panel before "+
				"applying again, and import the storage if it is there", err)
		}
		apiFailure(&resp.Diagnostics, "order the object storage", err)
		return
	}

	// Saved before the wait: the storage is ordered and billed from here on.
	id := created.ObjectStorageId
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("region"), plan.Region)...)

	storage, err := waitForObjectStorage(ctx, r.client, limit, id, plan.TotalPurchasedSpaceTB.ValueFloat64())
	if storage.ObjectStorageId != "" {
		plan.apply(storage)
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "finish the order of the object storage", fmt.Errorf("%w\n\n"+
			"The order is placed. OpenTofu now marks the storage as tainted, and the next apply would cancel it and order "+
			"another. To keep it, run `tofu untaint` with the address of this resource first", err))
	}
}

// apply takes over what Contabo reports but leaves what the configuration sets
// as it was planned. Should Contabo have done something else, the next plan
// shows it.
func (m *objectStorageResourceModel) apply(storage contabo.ObjectStorageResponse) {
	name := m.DisplayName
	m.objectStorageModel = objectStorageFromAPI(storage)
	if !name.IsNull() && !name.IsUnknown() {
		m.DisplayName = name
	}
	m.CurrentPurchasedSpaceTB = types.Float64Value(storage.TotalPurchasedSpaceTB)
	m.AutoScalingErrorMessage = types.StringValue(objectStorageAutoScalingError(storage.AutoScaling))
}

func objectStorageAutoScalingError(scaling contabo.AutoScalingTypeResponse) string {
	switch {
	case scaling.ErrorMessage != nil && *scaling.ErrorMessage != "":
		return *scaling.ErrorMessage
	case scaling.State == contabo.AutoScalingTypeResponseStateError:
		return "Contabo reports an error without a reason."
	default:
		return ""
	}
}

func (r *objectStorageResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state objectStorageResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := state.ID.ValueString()
	storage, err := readObjectStorage(ctx, r.client, id)
	if contabo.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the object storage", err)
		return
	}

	if state.Region.IsNull() {
		// After an import. A guess is not good enough here: a region that
		// differs from the configuration replaces the storage.
		region, err := objectStorageRegion(ctx, r.client, storage.Region)
		if err != nil {
			apiFailure(&resp.Diagnostics, "find out the region of the object storage", err)
			return
		}
		state.Region = types.StringValue(region)
	}
	state.apply(storage)
	state.DisplayName = types.StringValue(storage.DisplayName)
	// More space than configured is what automatic growth leads to. Taken over
	// here, it would make every later plan an attempt to shrink the storage.
	if state.TotalPurchasedSpaceTB.IsNull() || storage.TotalPurchasedSpaceTB < state.TotalPurchasedSpaceTB.ValueFloat64() {
		state.TotalPurchasedSpaceTB = types.Float64Value(storage.TotalPurchasedSpaceTB)
	}
	state.AutoScaling = state.AutoScaling.seen(storage.AutoScaling)

	if !state.CancelDate.IsNull() || storage.Status == contabo.ObjectStorageResponseStatusCANCELLED {
		end := "at the end of its term"
		if day := state.CancelDate.ValueString(); day != "" {
			end = "on " + day
		}
		resp.Diagnostics.AddWarning("The object storage is cancelled",
			fmt.Sprintf("Object storage %s (%s) ends %s, and its data is lost then. OpenTofu cannot take back the cancellation.",
				id, storage.DisplayName, end))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// seen turns Contabo's answer into the setting to compare the configuration
// with. The limit says nothing while automatic growth is off, so only the state
// counts then. Growth that is enabled but in error stays "enabled"; the fault
// is in auto_scaling_error_message.
func (a *objectStorageAutoScalingPlan) seen(scaling contabo.AutoScalingTypeResponse) *objectStorageAutoScalingPlan {
	off := scaling.State == contabo.AutoScalingTypeResponseStateDisabled
	if state, _ := a.wanted(); off && state == string(contabo.AutoScalingTypeRequestStateDisabled) {
		return a
	}
	state := contabo.AutoScalingTypeRequestStateEnabled
	if off {
		state = contabo.AutoScalingTypeRequestStateDisabled
	}
	return &objectStorageAutoScalingPlan{
		State:       types.StringValue(string(state)),
		SizeLimitTB: types.Float64Value(scaling.SizeLimitTB),
	}
}

func (r *objectStorageResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state objectStorageResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	limit, diags := plan.Timeouts.Update(ctx, objectStorageLimit)
	resp.Diagnostics.Append(diags...)
	// Checked again for a size that was not known when the plan was made.
	refuseSmallerObjectStorage(&resp.Diagnostics, state.TotalPurchasedSpaceTB, plan.TotalPurchasedSpaceTB)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()

	if !plan.DisplayName.IsUnknown() && !plan.DisplayName.Equal(state.DisplayName) {
		body := contabo.PatchObjectStorageRequest{DisplayName: plan.DisplayName.ValueString()}
		if _, err := r.client.UpdateObjectStorageWithResponse(ctx, id, &contabo.UpdateObjectStorageParams{}, body); err != nil {
			apiFailure(&resp.Diagnostics, "rename the object storage", err)
			return
		}
	}

	var resize contabo.UpgradeObjectStorageRequest
	// Automatic growth may already have bought what is asked for now.
	size := plan.TotalPurchasedSpaceTB.ValueFloat64()
	if size > state.CurrentPurchasedSpaceTB.ValueFloat64() {
		resize.TotalPurchasedSpaceTB = &size
	}
	growth, growthLimit := plan.AutoScaling.wanted()
	if hadGrowth, hadLimit := state.AutoScaling.wanted(); growth != hadGrowth || growthLimit != hadLimit {
		wanted := contabo.UpgradeAutoScalingTypeState(growth)
		resize.AutoScaling = &contabo.UpgradeAutoScalingType{State: &wanted, SizeLimitTB: &growthLimit}
	}

	var storage contabo.ObjectStorageResponse
	var err error
	if resize.TotalPurchasedSpaceTB != nil || resize.AutoScaling != nil {
		if _, err := r.client.UpgradeObjectStorageWithResponse(ctx, id, &contabo.UpgradeObjectStorageParams{}, resize); err != nil {
			apiFailure(&resp.Diagnostics, "change the size or automatic growth of the object storage", err)
			return
		}
		storage, err = waitForObjectStorage(ctx, r.client, limit, id, size)
	} else {
		storage, err = readObjectStorage(ctx, r.client, id)
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "see the change to the object storage through", err)
		return
	}
	plan.apply(storage)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *objectStorageResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var id types.String
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &id)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Without a date Contabo cancels to the next possible day.
	_, err := r.client.CancelObjectStorageWithResponse(ctx, id.ValueString(), &contabo.CancelObjectStorageParams{}, contabo.CancelObjectStorageRequest{})
	if err == nil || contabo.IsNotFound(err) {
		return
	}
	// The refusal is harmless if the storage was already cancelled, for
	// example in the customer panel.
	storage, readErr := readObjectStorage(ctx, r.client, id.ValueString())
	if contabo.IsNotFound(readErr) {
		return
	}
	if readErr == nil && (!storage.CancelDate.IsZero() || storage.Status == contabo.ObjectStorageResponseStatusCANCELLED) {
		return
	}
	apiFailure(&resp.Diagnostics, "cancel the object storage", err)
}

func (r *objectStorageResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !objectStorageID.MatchString(req.ID) {
		resp.Diagnostics.AddError("Not an object storage id",
			"An object storage is imported by its id, for example `tofu import contabo_object_storage.backup 4a6f95be-2ac0-4e3c-8eed-0dc67afed640`.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}

var objectStorageID = regexp.MustCompile(`^[0-9A-Fa-f]{8}(-[0-9A-Fa-f]{4}){3}-[0-9A-Fa-f]{12}$`)
