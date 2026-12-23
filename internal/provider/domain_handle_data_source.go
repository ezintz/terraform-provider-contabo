package provider

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

func domainHandleAttributes(idGiven bool) map[string]schema.Attribute {
	text := func(doc string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, MarkdownDescription: doc}
	}
	number := func() map[string]schema.Attribute {
		return map[string]schema.Attribute{"prefix": text("Country prefix, for example `+49`."), "number": text("The number without the country prefix.")}
	}
	id := schema.StringAttribute{Required: idGiven, Computed: !idGiven, MarkdownDescription: "Identifier of the handle, for example `CA1234O1`."}
	if idGiven {
		id.Validators = []validator.String{stringvalidator.RegexMatches(domainHandleID, "must be a handle id, for example CA1234O1")}
	}
	return map[string]schema.Attribute{
		"id":           id,
		"handle_type":  text("`person` or `organization`."),
		"alias":        text("Name the customer gave the handle."),
		"first_name":   text("First name."),
		"last_name":    text("Last name."),
		"organization": text("Name of the organization."),
		"email":        text("E-mail address."),
		"gender":       text("`male`, `female` or `na`."),
		"address": schema.SingleNestedAttribute{Computed: true, MarkdownDescription: "Postal address.", Attributes: map[string]schema.Attribute{
			"street": text("Street without the house number."), "street_number": text("House number."), "zip_code": text("Postal code."),
			"city": text("City."), "region": text("State, province or region."), "country": text("Country, for example `DE`."),
			"siret": text("SIRET number of a French business."),
		}},
		"phone": schema.SingleNestedAttribute{Computed: true, MarkdownDescription: "Telephone number.", Attributes: number()},
		"fax":   schema.SingleNestedAttribute{Computed: true, MarkdownDescription: "Fax number.", Attributes: number()},
		"birth_info": schema.SingleNestedAttribute{Computed: true, MarkdownDescription: "Date and place of birth.", Attributes: map[string]schema.Attribute{
			"date": text("Date of birth, for example `1990-05-17`."), "city": text("City of birth."),
			"zip_code": text("Postal code of the city of birth."), "country": text("Country of birth."),
		}},
		"legal_status":           text("Legal status of an organization: `company`, `association` or `other`."),
		"nic_it_entity_type":     text("Kind of owner for `.it` domains."),
		"pin":                    schema.StringAttribute{Computed: true, Sensitive: true, MarkdownDescription: "Italian tax code or VAT number, for `.it` domains."},
		"sidn_legal_form":        text("Legal form for `.nl` domains."),
		"sidn_legal_form_reg_no": text("Number in the Dutch trade register (KvK), for `.nl` domains."),
		"is_default":             schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether this is the default handle."},
		"tenant_id":              text("Contabo's branch the account belongs to, for example `DE`."),
		"customer_id":            text("Customer number of the account."),
	}
}

type domainHandleDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*domainHandleDataSource)(nil)

func newDomainHandleDataSource() datasource.DataSource { return &domainHandleDataSource{} }

func (d *domainHandleDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_domain_handle"
}

func (d *domainHandleDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "One domain contact (handle), found by its id. To find one by name, use `contabo_domain_handles`.",
		Attributes:          domainHandleAttributes(true),
	}
}

func (d *domainHandleDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config domainHandleModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	handle, err := readDomainHandle(ctx, d.client, config.ID.ValueString())
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the domain handle", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &handle)...)
}

type domainHandlesDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*domainHandlesDataSource)(nil)

func newDomainHandlesDataSource() datasource.DataSource { return &domainHandlesDataSource{} }

type domainHandleListModel struct {
	Name         types.String        `tfsdk:"name"`
	Search       types.String        `tfsdk:"search"`
	FirstName    types.String        `tfsdk:"first_name"`
	LastName     types.String        `tfsdk:"last_name"`
	HandleType   types.String        `tfsdk:"handle_type"`
	Countries    types.List          `tfsdk:"countries"`
	ShowDefaults types.Bool          `tfsdk:"show_defaults"`
	Handles      []domainHandleModel `tfsdk:"domain_handles"`
}

func (d *domainHandlesDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_domain_handles"
}

func (d *domainHandlesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "All domain contacts (handles) of the account, or those that match every filter given.",
		Attributes: map[string]schema.Attribute{
			"name":       schema.StringAttribute{Optional: true, MarkdownDescription: "Only handles whose name contains this text."},
			"search":     schema.StringAttribute{Optional: true, MarkdownDescription: "Only handles with this text in their id, name or organization."},
			"first_name": schema.StringAttribute{Optional: true, MarkdownDescription: "Only handles with this first name."},
			"last_name":  schema.StringAttribute{Optional: true, MarkdownDescription: "Only handles with this last name."},
			"handle_type": schema.StringAttribute{
				Optional: true, MarkdownDescription: "Only handles of this type: `person` or `organization`.",
				Validators: []validator.String{stringvalidator.OneOf("person", "organization")},
			},
			"countries": schema.ListAttribute{
				Optional: true, ElementType: types.StringType,
				MarkdownDescription: "Only handles available in these countries, given as two-letter codes.",
				Validators:          []validator.List{listvalidator.SizeAtLeast(1)},
			},
			"show_defaults": schema.BoolAttribute{
				Optional:            true,
				MarkdownDescription: "`true` to list the public handles as well, `false` to leave them out. Contabo decides when it is not set.",
			},
			"domain_handles": schema.ListNestedAttribute{
				Computed: true, MarkdownDescription: "The handles found, in the order Contabo returns them.",
				NestedObject: schema.NestedAttributeObject{Attributes: domainHandleAttributes(false)},
			},
		},
	}
}

func (d *domainHandlesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state domainHandleListModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var countries *string
	if !state.Countries.IsNull() {
		var codes []string
		resp.Diagnostics.Append(state.Countries.ElementsAs(ctx, &codes, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		joined := strings.Join(codes, ",")
		countries = &joined
	}
	found, err := contabo.All(func(page, size *int64) ([]contabo.HandleResponse, contabo.PaginationMeta, error) {
		reply, err := d.client.ListHandlesWithResponse(ctx, &contabo.ListHandlesParams{
			Page: page, Size: size, Name: state.Name.ValueStringPointer(), Search: state.Search.ValueStringPointer(),
			FirstName: state.FirstName.ValueStringPointer(), LastName: state.LastName.ValueStringPointer(),
			HandleType: state.HandleType.ValueStringPointer(), Countries: countries, ShowDefaults: state.ShowDefaults.ValueBoolPointer(),
		})
		if err != nil {
			return nil, contabo.PaginationMeta{}, err
		}
		if reply.JSON200 == nil {
			return nil, contabo.PaginationMeta{}, errNoData
		}
		return reply.JSON200.Data, reply.JSON200.UnderscorePagination, nil
	})
	if err != nil {
		apiFailure(&resp.Diagnostics, "list the domain handles", err)
		return
	}
	state.Handles = make([]domainHandleModel, 0, len(found))
	for _, handle := range found {
		state.Handles = append(state.Handles, domainHandleFromAPI(handle))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
