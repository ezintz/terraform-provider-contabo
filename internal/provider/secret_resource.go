package provider

import (
	"context"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type secretResource struct{ resourceClient }

var (
	_ resource.ResourceWithConfigure   = (*secretResource)(nil)
	_ resource.ResourceWithImportState = (*secretResource)(nil)
)

func newSecretResource() resource.Resource { return &secretResource{} }

type secretResourceModel struct {
	secretFields
	ValueWO        types.String `tfsdk:"value_wo"`
	ValueWOVersion types.Int64  `tfsdk:"value_wo_version"`
}

func (r *secretResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "contabo_secret"
}

func (r *secretResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A password or a public SSH key kept at Contabo, which a server can be installed with " +
			"(`root_password` and `ssh_keys` of `contabo_instance`).\n\n" +
			"Give the secret either as `value`, which OpenTofu stores in its state file, or as `value_wo`, which it " +
			"never stores. `value_wo` suits passwords; with it, Contabo is sent a new value only when " +
			"`value_wo_version` changes.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Number Contabo gave the secret.",
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Name of the secret, up to 255 characters.",
				Validators:          []validator.String{stringvalidator.LengthBetween(1, 255)},
			},
			"type": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "`password` or `ssh`. Changing it makes a new secret.",
				Validators:          []validator.String{stringvalidator.OneOf("password", "ssh")},
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"value": schema.StringAttribute{
				Optional:  true,
				Sensitive: true,
				MarkdownDescription: "The password or the public SSH key. Contabo wants a password to have 8 to 30 " +
					"characters with at least one upper case letter, one lower case letter and one digit or special " +
					"character. Stored in the state file; use `value_wo` to avoid that.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.ExactlyOneOf(path.MatchRoot("value"), path.MatchRoot("value_wo")),
				},
			},
			"value_wo": schema.StringAttribute{
				Optional:  true,
				Sensitive: true,
				WriteOnly: true,
				MarkdownDescription: "The password or the public SSH key, sent to Contabo but never written to the " +
					"plan or the state file. Needs `value_wo_version`.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.AlsoRequires(path.MatchRoot("value_wo_version")),
				},
			},
			"value_wo_version": schema.Int64Attribute{
				Optional: true,
				MarkdownDescription: "Any number. Because OpenTofu does not remember `value_wo`, it cannot see when " +
					"it changes; raise this number to have the new value sent to Contabo.",
			},
			"created_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "When the secret was created.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"updated_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "When the secret was last changed.",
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

// refreshed is what goes into the state after Contabo was asked about the
// secret. `value` is kept as planned or stored: the state must not gain a
// secret the configuration gave as write-only, and Contabo's description does
// not say whether a password is returned as it was sent.
func refreshed(current secretFields, kept secretResourceModel) secretResourceModel {
	current.Value = kept.Value
	return secretResourceModel{secretFields: current, ValueWOVersion: kept.ValueWOVersion}
}

func (r *secretResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan, config secretResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	// A write-only value exists in the configuration only; the plan holds
	// null in its place.
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	value := plan.Value.ValueString()
	if !config.ValueWO.IsNull() {
		value = config.ValueWO.ValueString()
	}

	reply, err := r.client.CreateSecretWithResponse(ctx, &contabo.CreateSecretParams{}, contabo.CreateSecretRequest{
		Name:  plan.Name.ValueString(),
		Type:  contabo.CreateSecretRequestType(plan.Type.ValueString()),
		Value: value,
	})
	if err != nil {
		apiFailure(&resp.Diagnostics, "create the secret", err)
		return
	}
	created, err := one(reply.JSON201, func(e *contabo.CreateSecretResponse) []contabo.SecretResponse { return e.Data })
	if err != nil {
		apiFailure(&resp.Diagnostics, "create the secret", err)
		return
	}
	state := refreshed(secretFromAPI(created), plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *secretResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state secretResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	current, err := readSecret(ctx, r.client, state.ID.ValueInt64())
	if contabo.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the secret", err)
		return
	}
	state = refreshed(current, state)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *secretResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state, config secretResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueInt64()

	body := contabo.UpdateSecretRequest{Name: plan.Name.ValueStringPointer()}
	switch {
	case !config.ValueWO.IsNull():
		// The version may have been set beside a stored `value` already, so it need
		// not change when the configuration moves from there to `value_wo`.
		if !plan.ValueWOVersion.Equal(state.ValueWOVersion) || !state.Value.IsNull() {
			body.Value = config.ValueWO.ValueStringPointer()
		}
	case !plan.Value.Equal(state.Value):
		body.Value = plan.Value.ValueStringPointer()
	}
	reply, err := r.client.UpdateSecretWithResponse(ctx, id, &contabo.UpdateSecretParams{}, body)
	if err == nil && reply.JSON200 == nil {
		// Nothing would ever show that Contabo has not got a value that is
		// recorded here, so an answer that does not promise it is no success.
		err = unexpectedAnswer(reply)
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "change the secret", err)
		return
	}
	// Saved before the secret is read back. A later refresh does not compare the
	// value, so if the read fails, nothing else would tell OpenTofu that Contabo
	// has the new one, and going back to the old value would do nothing.
	state.Name, state.Value, state.ValueWOVersion = plan.Name, plan.Value, plan.ValueWOVersion
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)

	current, err := readSecret(ctx, r.client, id)
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the secret after changing it", err)
		return
	}
	newState := refreshed(current, plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
}

func (r *secretResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state secretResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := r.client.DeleteSecretWithResponse(ctx, state.ID.ValueInt64(), &contabo.DeleteSecretParams{})
	if err != nil && !contabo.IsNotFound(err) {
		apiFailure(&resp.Diagnostics, "delete the secret", err)
	}
}

func (r *secretResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, err := strconv.ParseInt(req.ID, 10, 64)
	if err != nil {
		resp.Diagnostics.AddError("Not a secret id", "A secret is imported by its number, for example `tofu import contabo_secret.root 12345`.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}
