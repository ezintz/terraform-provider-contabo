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

type tagResource struct{ resourceClient }

var (
	_ resource.ResourceWithConfigure   = (*tagResource)(nil)
	_ resource.ResourceWithImportState = (*tagResource)(nil)
)

func newTagResource() resource.Resource { return &tagResource{} }

func (r *tagResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "contabo_tag"
}

func (r *tagResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A tag: a coloured label that can be put on servers, images, object storages and " +
			"other objects with `contabo_tag_assignment`, to group them and to limit what a role may touch.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Number Contabo gave the tag.",
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Name, up to 255 letters, digits, colons, dashes and underscores.",
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, 255),
				},
			},
			"color": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Colour as six hexadecimal digits after a `#`, for example `#0A78C3`.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`), "must be a # followed by six hexadecimal digits"),
				},
			},
			"description": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(""),
				MarkdownDescription: "What the tag is for, up to 255 characters.",
				Validators: []validator.String{
					stringvalidator.LengthAtMost(255),
				},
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

func (r *tagResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan tagModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body := contabo.CreateTagRequest{Name: plan.Name.ValueString(), Color: plan.Color.ValueString()}
	if description := plan.Description.ValueString(); description != "" {
		body.Description = &description
	}
	reply, err := r.client.CreateTagWithResponse(ctx, &contabo.CreateTagParams{}, body)
	if err != nil {
		apiFailure(&resp.Diagnostics, "create the tag", err)
		return
	}
	created, err := made(reply, reply.JSON201, func(e *contabo.CreateTagResponse) []contabo.CreateTagResponseData { return e.Data })
	if err != nil {
		apiFailure(&resp.Diagnostics, "create the tag", err)
		return
	}

	// The id is saved before the tag is read back, so that a failure of the
	// second call leaves a tag OpenTofu knows about and not an orphan.
	plan.ID = types.Int64Value(created.TagId)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), plan.ID)...)

	state, err := readTag(ctx, r.client, created.TagId)
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the tag after creating it", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *tagResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state tagModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	current, err := readTag(ctx, r.client, state.ID.ValueInt64())
	if contabo.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the tag", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &current)...)
}

func (r *tagResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state tagModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueInt64()

	body := contabo.UpdateTagRequest{
		Name:        plan.Name.ValueStringPointer(),
		Color:       plan.Color.ValueStringPointer(),
		Description: plan.Description.ValueStringPointer(),
	}
	if _, err := r.client.UpdateTagWithResponse(ctx, id, &contabo.UpdateTagParams{}, body); err != nil {
		apiFailure(&resp.Diagnostics, "change the tag", err)
		return
	}

	current, err := readTag(ctx, r.client, id)
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the tag after changing it", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &current)...)
}

func (r *tagResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state tagModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := r.client.DeleteTagWithResponse(ctx, state.ID.ValueInt64(), &contabo.DeleteTagParams{})
	if err != nil && !contabo.IsNotFound(err) {
		apiFailure(&resp.Diagnostics, "delete the tag", err)
	}
}

func (r *tagResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, err := strconv.ParseInt(req.ID, 10, 64)
	if err != nil {
		resp.Diagnostics.AddError("Not a tag id", "A tag is imported by its number, for example `tofu import contabo_tag.web 12345`.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}
