package provider

import (
	"context"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type userResource struct{ resourceClient }

var (
	_ resource.ResourceWithConfigure   = (*userResource)(nil)
	_ resource.ResourceWithImportState = (*userResource)(nil)
)

func newUserResource() resource.Resource { return &userResource{} }

func (r *userResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "contabo_user"
}

func (r *userResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	const replaceEmail = "Contabo cannot change the address of another user, so a new address replaces the user."
	keepBool := []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}
	keepString := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}

	resp.Schema = schema.Schema{
		MarkdownDescription: "A person who may log in to the Contabo account. What the user may do comes from " +
			"the roles given, see `contabo_role`.\n\n" +
			"No password can be set here; the user chooses one through an e-mail from Contabo. " +
			"Once, after a user was created, no invitation e-mail arrived until it was requested again; whether Contabo or " +
			"this provider was the cause is not known. If none arrives, `contabo_user_email_verification` sends the e-mail " +
			"that confirms the address again, and `contabo_user_password_reset` sends one for setting a password.\n\n" +
			"Destroying the resource deletes the user. To lock a user out for a while, set `enabled` to `false`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Identifier Contabo gave the user.",
				PlanModifiers:       keepString,
			},
			"first_name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "First name, up to 255 characters.",
				Validators:          []validator.String{stringvalidator.LengthBetween(1, 255)},
			},
			"last_name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Last name, up to 255 characters.",
				Validators:          []validator.String{stringvalidator.LengthBetween(1, 255)},
			},
			"email": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "E-mail address the user logs in with and receives the activation and password " +
					"links at, up to 255 characters. **Changing it deletes the user and creates a new one with a new " +
					"id**, because Contabo offers no call that changes the address of another user. Users can change " +
					"their own address; write the new one here afterwards.",
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, 255),
					stringvalidator.RegexMatches(regexp.MustCompile(`^[^\s@]+@[^\s@]+$`), "must be an e-mail address"),
				},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplaceIf(
					func(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
						resp.RequiresReplace = !strings.EqualFold(req.StateValue.ValueString(), req.PlanValue.ValueString())
					}, replaceEmail, replaceEmail)},
			},
			"email_verified": schema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "Whether the user has confirmed the e-mail address.",
			},
			"enabled": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
				MarkdownDescription: "Whether the user can log in. `true` when left out.",
			},
			"totp": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Whether logging in needs a one-time code from an app as a second factor. " +
					"When left out, a new user starts without it and a later change made by the user is kept.",
				PlanModifiers: keepBool,
			},
			"secondary_email": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Whether logging in needs a code sent to a second e-mail address. Switching it on " +
					"asks the user for that address at the next login; switching it off removes the address at once. " +
					"When left out, the setting is not touched.",
				PlanModifiers: keepBool,
			},
			"secondary_email_address": schema.StringAttribute{
				Computed: true,
				MarkdownDescription: "The confirmed second e-mail address. Empty while `secondary_email` is off or the " +
					"user has not finished setting it up.",
			},
			"locale": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Language: `de-DE`, `de`, `en-US`, `en`, `es-ES`, `es`, `pt-BR` or `pt`.",
				Validators:          []validator.String{stringvalidator.OneOf("de-DE", "de", "en-US", "en", "es-ES", "es", "pt-BR", "pt")},
			},
			"roles": schema.SetAttribute{
				ElementType:         types.Int64Type,
				Optional:            true,
				Computed:            true,
				Default:             setdefault.StaticValue(accountIDSet(nil)),
				MarkdownDescription: "Numbers of the roles the user has. When left out, the user has none, and roles given elsewhere are taken away.",
				Validators:          []validator.Set{setvalidator.ValueInt64sAre(int64validator.AtLeast(1))},
			},
			"owner": schema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "Whether this is the owner of the account, who may do everything whatever the roles say.",
				PlanModifiers:       keepBool,
			},
			"send_invoice_email": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Whether the user receives invoices by e-mail and is an invoice contact. Contabo offers " +
					"this only for users with the Full Access role. When left out, the setting is not touched.",
				PlanModifiers: keepBool,
			},
			"tenant_id":   schema.StringAttribute{Computed: true, MarkdownDescription: accountTenantText, PlanModifiers: keepString},
			"customer_id": schema.StringAttribute{Computed: true, MarkdownDescription: accountCustomerText, PlanModifiers: keepString},
		},
	}
}

func (r *userResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan userModel
	var roles []int64
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(plan.Roles.ElementsAs(ctx, &roles, false)...)
	if resp.Diagnostics.HasError() {
		return
	}

	reply, err := r.client.CreateUserWithResponse(ctx, &contabo.CreateUserParams{}, contabo.CreateUserRequest{
		FirstName:        plan.FirstName.ValueString(),
		LastName:         plan.LastName.ValueString(),
		Email:            plan.Email.ValueString(),
		Enabled:          plan.Enabled.ValueBool(),
		Totp:             plan.TOTP.ValueBool(),
		Locale:           contabo.CreateUserRequestLocale(plan.Locale.ValueString()),
		Roles:            &roles,
		SecondaryEmail:   userSwitch(plan.SecondaryEmail, types.BoolNull()),
		SendInvoiceEmail: userSwitch(plan.SendInvoiceEmail, types.BoolNull()),
	})
	if err != nil {
		apiFailure(&resp.Diagnostics, "create the user", err)
		return
	}
	created, err := made(reply, reply.JSON201, func(e *contabo.CreateUserResponse) []contabo.CreateUserResponseData { return e.Data })
	if err != nil {
		apiFailure(&resp.Diagnostics, "create the user", err)
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), created.UserId)...)

	state, err := readUser(ctx, r.client, created.UserId)
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the user after creating it", err)
		return
	}
	state.keepEmailSpelling(plan.Email)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *userResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state userModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	current, err := readUser(ctx, r.client, state.ID.ValueString())
	if contabo.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the user", err)
		return
	}
	current.keepEmailSpelling(state.Email)
	resp.Diagnostics.Append(resp.State.Set(ctx, &current)...)
}

func (r *userResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state userModel
	var roles []int64
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(plan.Roles.ElementsAs(ctx, &roles, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()

	locale := contabo.UpdateUserRequestLocale(plan.Locale.ValueString())
	_, err := r.client.UpdateUserWithResponse(ctx, id, &contabo.UpdateUserParams{}, contabo.UpdateUserRequest{
		FirstName:        plan.FirstName.ValueStringPointer(),
		LastName:         plan.LastName.ValueStringPointer(),
		Enabled:          plan.Enabled.ValueBoolPointer(),
		Totp:             userSwitch(plan.TOTP, state.TOTP),
		SecondaryEmail:   userSwitch(plan.SecondaryEmail, state.SecondaryEmail),
		SendInvoiceEmail: userSwitch(plan.SendInvoiceEmail, state.SendInvoiceEmail),
		Locale:           &locale,
		Roles:            &roles,
	})
	if err != nil {
		apiFailure(&resp.Diagnostics, "change the user", err)
		return
	}

	current, err := readUser(ctx, r.client, id)
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the user after changing it", err)
		return
	}
	current.keepEmailSpelling(plan.Email)
	resp.Diagnostics.Append(resp.State.Set(ctx, &current)...)
}

// userSwitch returns the value to send, or nil when there is nothing to change.
// The second factors belong to the user, and the invoice switch is refused for
// users without full access, so neither is sent without need.
func userSwitch(want, have types.Bool) *bool {
	if want.IsUnknown() || want.Equal(have) {
		return nil
	}
	return want.ValueBoolPointer()
}

func (r *userResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state userModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := r.client.DeleteUserWithResponse(ctx, state.ID.ValueString(), &contabo.DeleteUserParams{})
	if err != nil && !contabo.IsNotFound(err) {
		apiFailure(&resp.Diagnostics, "delete the user", err)
	}
}

func (r *userResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if _, err := uuid.Parse(req.ID); err != nil {
		resp.Diagnostics.AddError("Not a user id",
			"A user is imported by its id and not by its e-mail address, for example `tofu import contabo_user.jane 6cdf5968-f9fe-4192-97c2-f349e813c5e8`.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}
