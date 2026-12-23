package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

// userCommand is one of the calls that make Contabo do something for a user
// and leave nothing to read back. They differ in the call and the words only.
type userCommand struct {
	typeName    string
	description string
	doing       string // completes "Could not …"
	redirectFor string // what the link leads on from; empty when the call takes no address
	run         func(ctx context.Context, client *contabo.ClientWithResponses, userID string, redirectURL *string) error
}

const ownUserOnly = "**Contabo accepts this only for the user the provider itself logs in as**, and refuses it for " +
	"every other user of the account."

var userCommands = []userCommand{
	{
		typeName:    "contabo_user_password_reset",
		description: "Sends a user the e-mail with which a new password is set, once, when this resource is created.",
		doing:       "send the e-mail for a new password",
		redirectFor: "setting the password",
		run: func(ctx context.Context, client *contabo.ClientWithResponses, userID string, redirectURL *string) error {
			_, err := client.ResetPasswordWithResponse(ctx, userID, &contabo.ResetPasswordParams{RedirectUrl: redirectURL})
			return err
		},
	},
	{
		typeName: "contabo_user_email_verification",
		description: "Sends a user the e-mail that confirms the e-mail address again, once, when this resource is created. " +
			"Whether the address is confirmed is shown by `email_verified` of `contabo_user`.",
		doing:       "send the e-mail that confirms the address",
		redirectFor: "confirming the address",
		run: func(ctx context.Context, client *contabo.ClientWithResponses, userID string, redirectURL *string) error {
			_, err := client.ResendEmailVerificationWithResponse(ctx, userID, &contabo.ResendEmailVerificationParams{RedirectUrl: redirectURL})
			return err
		},
	},
	{
		typeName: "contabo_user_email_change_request",
		description: "Asks Contabo to start changing the e-mail address of a user, once, when this resource is created. " +
			"The request does not carry the new address, so the user has to finish the change with Contabo.\n\n" + ownUserOnly +
			"\n\nOnce the change is complete, the provider's own `api_user` and the `email` of a `contabo_user` for this user have to be updated as well.",
		doing: "request the change of the e-mail address",
		run: func(ctx context.Context, client *contabo.ClientWithResponses, userID string, _ *string) error {
			_, err := client.RequestEmailChangeWithResponse(ctx, userID, &contabo.RequestEmailChangeParams{})
			return err
		},
	},
	{
		typeName: "contabo_user_recovery_codes_reset",
		description: "Makes a user generate new recovery codes for the second factor at the next login, once, when this resource is created. " +
			"The user must have a second factor set up.\n\n" + ownUserOnly,
		doing: "request new recovery codes",
		run: func(ctx context.Context, client *contabo.ClientWithResponses, userID string, _ *string) error {
			_, err := client.RequestRecoveryCodesResetWithResponse(ctx, userID, &contabo.RequestRecoveryCodesResetParams{})
			return err
		},
	},
}

func userCommandResources() []func() resource.Resource {
	var all []func() resource.Resource
	for _, command := range userCommands {
		all = append(all, func() resource.Resource { return &userCommandResource{command: command} })
	}
	return all
}

type userCommandResource struct {
	resourceClient
	command userCommand
}

var _ resource.ResourceWithConfigure = (*userCommandResource)(nil)

func (r *userCommandResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = r.command.typeName
}

func (r *userCommandResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attributes := map[string]schema.Attribute{
		"user_id": schema.StringAttribute{
			Required:            true,
			MarkdownDescription: "Identifier of the user. Changing it runs the command again.",
			Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
		},
		"triggers": schema.MapAttribute{
			Optional:            true,
			ElementType:         types.StringType,
			MarkdownDescription: "Any text values. Changing one runs the command again.",
			PlanModifiers:       []planmodifier.Map{mapplanmodifier.RequiresReplace()},
		},
	}
	if r.command.redirectFor != "" {
		attributes["redirect_url"] = schema.StringAttribute{
			Optional: true,
			MarkdownDescription: "Address the user is sent on to after " + r.command.redirectFor +
				". Changing it runs the command again.",
			Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
			PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
		}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: r.command.description + "\n\nChanging any attribute runs it again. Destroying this resource does nothing.",
		Attributes:          attributes,
	}
}

func (r *userCommandResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var userID, redirectURL types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("user_id"), &userID)...)
	if r.command.redirectFor != "" {
		resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("redirect_url"), &redirectURL)...)
	}
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.command.run(ctx, r.client, userID.ValueString(), redirectURL.ValueStringPointer()); err != nil {
		apiFailure(&resp.Diagnostics, r.command.doing, err)
		return
	}
	resp.State.Raw = req.Plan.Raw
}

// Read leaves the state alone: Contabo keeps no record of the command, and a
// user deleted since must not make OpenTofu plan to run it a second time.
func (r *userCommandResource) Read(context.Context, resource.ReadRequest, *resource.ReadResponse) {
}

// Update is never reached, because every attribute replaces the resource.
func (r *userCommandResource) Update(context.Context, resource.UpdateRequest, *resource.UpdateResponse) {
}

func (r *userCommandResource) Delete(context.Context, resource.DeleteRequest, *resource.DeleteResponse) {
}
