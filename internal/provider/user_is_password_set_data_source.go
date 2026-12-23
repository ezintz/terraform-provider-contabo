package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type userIsPasswordSetDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*userIsPasswordSetDataSource)(nil)

func newUserIsPasswordSetDataSource() datasource.DataSource { return &userIsPasswordSetDataSource{} }

type userIsPasswordSetModel struct {
	UserID        types.String `tfsdk:"user_id"`
	IsPasswordSet types.Bool   `tfsdk:"is_password_set"`
	TenantID      types.String `tfsdk:"tenant_id"`
	CustomerID    types.String `tfsdk:"customer_id"`
}

func (d *userIsPasswordSetDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_user_is_password_set"
}

func (d *userIsPasswordSetDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Whether a user has chosen a password yet. `contabo_user_password_reset` sends the e-mail for it again.",
		Attributes: map[string]schema.Attribute{
			"user_id": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Identifier of the user. When left out, the user the provider logs in as.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"is_password_set": schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the user has set a password."},
			"tenant_id":       schema.StringAttribute{Computed: true, MarkdownDescription: accountTenantText},
			"customer_id":     schema.StringAttribute{Computed: true, MarkdownDescription: accountCustomerText},
		},
	}
}

func (d *userIsPasswordSetDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state userIsPasswordSetModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	reply, err := d.client.RetrieveUserIsPasswordSetWithResponse(ctx, &contabo.RetrieveUserIsPasswordSetParams{UserId: state.UserID.ValueStringPointer()})
	if err != nil {
		apiFailure(&resp.Diagnostics, "read whether the user has a password", err)
		return
	}
	answer, err := one(reply.JSON200, func(e *contabo.FindUserIsPasswordSetResponse) []contabo.UserIsPasswordSetResponse { return e.Data })
	if err != nil {
		apiFailure(&resp.Diagnostics, "read whether the user has a password", err)
		return
	}
	state.IsPasswordSet = types.BoolValue(answer.IsPasswordSet)
	state.TenantID = types.StringValue(answer.TenantId)
	state.CustomerID = types.StringValue(answer.CustomerId)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
