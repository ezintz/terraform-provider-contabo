package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type objectStorageCredentialRegenerationResource struct{ resourceClient }

var _ resource.ResourceWithConfigure = (*objectStorageCredentialRegenerationResource)(nil)

func newObjectStorageCredentialRegenerationResource() resource.Resource {
	return &objectStorageCredentialRegenerationResource{}
}

type objectStorageCredentialRegenerationModel struct {
	UserID          types.String `tfsdk:"user_id"`
	ObjectStorageID types.String `tfsdk:"object_storage_id"`
	CredentialID    types.Int64  `tfsdk:"credential_id"`
	Triggers        types.Map    `tfsdk:"triggers"`
	AccessKey       types.String `tfsdk:"access_key"`
	SecretKey       types.String `tfsdk:"secret_key"`
}

func (r *objectStorageCredentialRegenerationResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "contabo_object_storage_credential_regeneration"
}

func (r *objectStorageCredentialRegenerationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replaces := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	notEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Replaces the secret key a user has for an object storage, once, when this resource is created.\n\n" +
			"**The old secret key stops working.** Every client that still uses it (backups, applications, scripts) is " +
			"locked out of the storage until it is given the new one.\n\n" +
			"Changing any attribute replaces the key again. Destroying this resource does nothing; the new key stays " +
			"valid. " + objectStorageKeysInState,
		Attributes: map[string]schema.Attribute{
			"user_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Identifier of the user the keys belong to. Changing it replaces the key of the other user.",
				Validators:          notEmpty,
				PlanModifiers:       replaces,
			},
			"object_storage_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Identifier of the object storage the keys open. Changing it replaces the key for the other storage.",
				Validators:          notEmpty,
				PlanModifiers:       replaces,
			},
			"credential_id": schema.Int64Attribute{
				Required:            true,
				MarkdownDescription: "Number of the pair of keys, from `contabo_object_storage_credentials`. Changing it replaces the key of the other pair.",
				Validators:          []validator.Int64{int64validator.AtLeast(1)},
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"triggers": schema.MapAttribute{
				Optional:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Any text values. Changing one replaces the secret key again.",
				PlanModifiers:       []planmodifier.Map{mapplanmodifier.RequiresReplace()},
			},
			"access_key": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "S3 access key that belongs to the new secret key.",
			},
			"secret_key": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "The secret key now valid. It follows a later replacement made elsewhere.",
			},
		},
	}
}

func (r *objectStorageCredentialRegenerationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan objectStorageCredentialRegenerationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	reply, err := r.client.RegenerateObjectStorageCredentialsWithResponse(ctx, plan.UserID.ValueString(),
		plan.ObjectStorageID.ValueString(), plan.CredentialID.ValueInt64(), &contabo.RegenerateObjectStorageCredentialsParams{})
	if err != nil {
		apiFailure(&resp.Diagnostics, "replace the secret key", err)
		return
	}
	credential, err := made(reply, reply.JSON200, func(e *contabo.FindCredentialResponse) []contabo.CredentialData { return e.Data })
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the new secret key", err)
		return
	}
	plan.AccessKey = types.StringValue(credential.AccessKey)
	plan.SecretKey = types.StringValue(credential.SecretKey)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Read keeps the keys current for whoever uses them from here. Keys that are
// gone leave the state alone: they must not make OpenTofu plan a second
// replacement.
func (r *objectStorageCredentialRegenerationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state objectStorageCredentialRegenerationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	credential, err := readObjectStorageCredential(ctx, r.client, state.UserID.ValueString(),
		state.ObjectStorageID.ValueString(), state.CredentialID.ValueInt64())
	if contabo.IsNotFound(err) {
		return
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the keys of the object storage", err)
		return
	}
	state.AccessKey = types.StringValue(credential.AccessKey)
	state.SecretKey = types.StringValue(credential.SecretKey)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update is never reached, because every attribute replaces the resource.
func (r *objectStorageCredentialRegenerationResource) Update(context.Context, resource.UpdateRequest, *resource.UpdateResponse) {
}

func (r *objectStorageCredentialRegenerationResource) Delete(context.Context, resource.DeleteRequest, *resource.DeleteResponse) {
}
