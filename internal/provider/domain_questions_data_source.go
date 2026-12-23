package provider

import (
	"context"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type domainAvailabilityDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*domainAvailabilityDataSource)(nil)

func newDomainAvailabilityDataSource() datasource.DataSource { return &domainAvailabilityDataSource{} }

type domainAvailabilityModel struct {
	Domain    types.String `tfsdk:"domain"`
	Available types.Bool   `tfsdk:"available"`
}

func (d *domainAvailabilityDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_domain_availability"
}

func (d *domainAvailabilityDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Whether a domain is free to be registered. It is asked anew on every plan, so the answer turns to " +
			"`false` once the domain is registered, by yourself too; do not make the `contabo_domain` depend on it.",
		Attributes: map[string]schema.Attribute{
			"domain": schema.StringAttribute{
				Required: true, MarkdownDescription: "Name of the domain, for example `example.com`.", Validators: domainNameRules(),
			},
			"available": schema.BoolAttribute{Computed: true, MarkdownDescription: "`true` when the domain can be registered."},
		},
	}
}

func (d *domainAvailabilityDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state domainAvailabilityModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Contabo answers with the status alone: 204 for free, 404 for taken.
	_, err := d.client.ValidateDomainAvailabilityWithResponse(ctx, state.Domain.ValueString(), &contabo.ValidateDomainAvailabilityParams{})
	if err != nil && !contabo.IsNotFound(err) {
		apiFailure(&resp.Diagnostics, "check whether the domain is free", err)
		return
	}
	state.Available = types.BoolValue(err == nil)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

type domainSuggestionsDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*domainSuggestionsDataSource)(nil)

func newDomainSuggestionsDataSource() datasource.DataSource { return &domainSuggestionsDataSource{} }

type domainSuggestionsModel struct {
	Query       types.String            `tfsdk:"query"`
	TLDs        types.List              `tfsdk:"tlds"`
	Limit       types.Int64             `tfsdk:"limit"`
	Premium     types.Bool              `tfsdk:"premium"`
	Suggestions []domainSuggestionModel `tfsdk:"domain_suggestions"`
}

type domainSuggestionModel struct {
	Domain    types.String `tfsdk:"domain"`
	Available types.Bool   `tfsdk:"available"`
	Premium   types.Bool   `tfsdk:"premium"`
}

func (d *domainSuggestionsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_domain_suggestions"
}

func (d *domainSuggestionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Names similar to a wished one that are free to be registered. The answer can differ from one plan to the next.",
		Attributes: map[string]schema.Attribute{
			"query": schema.StringAttribute{
				Required: true, MarkdownDescription: "The wished name, with or without a top-level domain, for example `myshop` or `myshop.com`.",
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"tlds": schema.ListAttribute{
				Optional: true, ElementType: types.StringType,
				MarkdownDescription: "Top-level domains to look in. Left out, Contabo looks in `com`, `net`, `org`, `info`, `de`, `at`, `ch`, `me` and `ai`.",
				Validators:          []validator.List{listvalidator.SizeAtLeast(1)},
			},
			"limit": schema.Int64Attribute{
				Optional: true, MarkdownDescription: "Most suggestions to return, 1 to 100.",
				Validators: []validator.Int64{int64validator.Between(1, 100)},
			},
			"premium": schema.BoolAttribute{Optional: true, MarkdownDescription: "Whether to include premium names, which cost more than others."},
			"domain_suggestions": schema.ListNestedAttribute{
				Computed: true, MarkdownDescription: "The suggestions, in the order Contabo returns them.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"domain":    schema.StringAttribute{Computed: true, MarkdownDescription: "Suggested domain."},
					"available": schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether it can be registered."},
					"premium":   schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether it is a premium name, which costs more than others."},
				}},
			},
		},
	}
}

func (d *domainSuggestionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state domainSuggestionsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	params := &contabo.SuggestDomainsParams{Query: state.Query.ValueString(), Premium: state.Premium.ValueBoolPointer()}
	if !state.TLDs.IsNull() {
		var tlds []string
		resp.Diagnostics.Append(state.TLDs.ElementsAs(ctx, &tlds, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		params.Tlds = &tlds
	}
	if !state.Limit.IsNull() {
		limit := float64(state.Limit.ValueInt64())
		params.Limit = &limit
	}
	reply, err := d.client.SuggestDomainsWithResponse(ctx, params)
	if err == nil && reply.JSON200 == nil {
		err = errNoData
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "get domain suggestions", err)
		return
	}
	state.Suggestions = make([]domainSuggestionModel, 0, len(reply.JSON200.Data))
	for _, s := range reply.JSON200.Data {
		state.Suggestions = append(state.Suggestions, domainSuggestionModel{
			Domain: types.StringValue(s.Domain), Available: types.BoolValue(s.Available), Premium: types.BoolValue(s.Premium),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

type domainPendingActionsDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*domainPendingActionsDataSource)(nil)

func newDomainPendingActionsDataSource() datasource.DataSource {
	return &domainPendingActionsDataSource{}
}

type domainPendingActionsModel struct {
	Actions []domainPendingActionModel `tfsdk:"domain_pending_actions"`
}

type domainPendingActionModel struct {
	Domain    types.String `tfsdk:"domain"`
	DomainID  types.String `tfsdk:"domain_id"`
	EventType types.String `tfsdk:"event_type"`
	EventID   types.String `tfsdk:"event_id"`
	CreatedOn types.String `tfsdk:"created_on"`
}

func (d *domainPendingActionsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_domain_pending_actions"
}

func (d *domainPendingActionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	text := func(doc string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, MarkdownDescription: doc}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Domains another registrar has asked to take over and for which the request is still unanswered. " +
			"Answer with `contabo_domain_transfer_out`.\n\n" +
			"An empty list is no proof that nothing is waiting: Contabo reports requests only for customers whose domains " +
			"run through its registrar OpusDNS, and an empty list for everyone else.",
		Attributes: map[string]schema.Attribute{
			"domain_pending_actions": schema.ListNestedAttribute{
				Computed: true, MarkdownDescription: "The requests waiting for an answer.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"domain":     text("Name of the domain."),
					"domain_id":  text("Identifier of the domain at OpusDNS."),
					"event_type": text("Kind of request; always `OUTBOUND_TRANSFER`."),
					"event_id":   text("Identifier of the request at OpusDNS."),
					"created_on": text("When the request was made."),
				}},
			},
		},
	}
}

func (d *domainPendingActionsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	reply, err := d.client.ListPendingActionsWithResponse(ctx, &contabo.ListPendingActionsParams{})
	if err == nil && reply.JSON200 == nil {
		err = errNoData
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "list the pending domain transfers", err)
		return
	}
	state := domainPendingActionsModel{Actions: make([]domainPendingActionModel, 0, len(reply.JSON200.Data))}
	for _, a := range reply.JSON200.Data {
		state.Actions = append(state.Actions, domainPendingActionModel{
			Domain: types.StringValue(a.Domain), DomainID: types.StringValue(a.DomainId),
			EventType: types.StringValue(a.EventType), EventID: types.StringValue(a.EventId),
			CreatedOn: types.StringValue(a.CreatedOn.Format(time.RFC3339)),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
