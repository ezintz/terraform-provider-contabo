package provider

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type tagAssignmentResource struct{ resourceClient }

var (
	_ resource.ResourceWithConfigure   = (*tagAssignmentResource)(nil)
	_ resource.ResourceWithImportState = (*tagAssignmentResource)(nil)
)

func newTagAssignmentResource() resource.Resource { return &tagAssignmentResource{} }

func (r *tagAssignmentResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "contabo_tag_assignment"
}

func (r *tagAssignmentResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replaces := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Puts a tag on a server, a custom image or an object storage.\n\n" +
			"A tag can also restrict who may use an object: users whose role is limited to the tag gain access to the " +
			"object when it is tagged, and lose it when this resource is destroyed.",
		Attributes: map[string]schema.Attribute{
			"tag_id": schema.Int64Attribute{
				Required:            true,
				MarkdownDescription: "Number of the tag. Changing it takes the old tag off and puts the new one on.",
				Validators:          []validator.Int64{int64validator.AtLeast(1)},
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"resource_type": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "What kind of object is tagged: " + taggableDoc + ". Changing it replaces the assignment.",
				Validators:          taggableValidators(),
				PlanModifiers:       replaces,
			},
			"resource_id": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "Id of the tagged object: the number of a server, or the identifier of an image or object storage. " +
					"Changing it replaces the assignment.",
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: replaces,
			},
			"tag_name":      schema.StringAttribute{Computed: true, MarkdownDescription: "Name of the tag."},
			"resource_name": schema.StringAttribute{Computed: true, MarkdownDescription: "Name of the tagged object."},
			"tenant_id":     schema.StringAttribute{Computed: true, MarkdownDescription: "Contabo's branch the account belongs to, for example `DE`."},
			"customer_id":   schema.StringAttribute{Computed: true, MarkdownDescription: "Customer number of the account."},
		},
	}
}

func (r *tagAssignmentResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan tagAssignmentModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := r.client.CreateAssignmentWithResponse(ctx, plan.TagID.ValueInt64(), plan.ResourceType.ValueString(),
		plan.ResourceID.ValueString(), &contabo.CreateAssignmentParams{})
	if err != nil {
		apiFailure(&resp.Diagnostics, "put the tag on the object", err)
		return
	}
	// The three parts are what the assignment is found by, so they are saved
	// before anything else can fail.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("tag_id"), plan.TagID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("resource_type"), plan.ResourceType)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("resource_id"), plan.ResourceID)...)

	current, err := readTagAssignment(ctx, r.client, plan)
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the tag assignment after creating it", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &current)...)
}

func (r *tagAssignmentResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state tagAssignmentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	current, err := readTagAssignment(ctx, r.client, state)
	if contabo.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the tag assignment", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &current)...)
}

// Update is never reached, because every attribute that can be set replaces
// the resource.
func (r *tagAssignmentResource) Update(context.Context, resource.UpdateRequest, *resource.UpdateResponse) {
}

func (r *tagAssignmentResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state tagAssignmentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := r.client.DeleteAssignmentWithResponse(ctx, state.TagID.ValueInt64(), state.ResourceType.ValueString(),
		state.ResourceID.ValueString(), &contabo.DeleteAssignmentParams{})
	if err != nil && !contabo.IsNotFound(err) {
		apiFailure(&resp.Diagnostics, "take the tag off the object", err)
	}
}

func (r *tagAssignmentResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(req.ID, "/")
	var tagID int64
	var err error
	if len(parts) == 3 {
		tagID, err = strconv.ParseInt(parts[0], 10, 64)
	}
	if len(parts) != 3 || err != nil || !slices.Contains(taggable, parts[1]) || parts[2] == "" {
		resp.Diagnostics.AddError("Not a tag assignment",
			"A tag assignment is imported as <tag id>/<resource type>/<resource id>, "+
				"for example `tofu import contabo_tag_assignment.web 12345/instance/23456`. "+
				"The resource type is one of "+strings.Join(taggable, ", ")+".")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("tag_id"), tagID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("resource_type"), parts[1])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("resource_id"), parts[2])...)
}
