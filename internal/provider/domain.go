package provider

import (
	"context"
	"regexp"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

// domainFacts is what only Contabo decides about a domain. The resource and
// the data sources each add the name, the name servers and the contacts.
type domainFacts struct {
	SLD                     types.String `tfsdk:"sld"`
	TLD                     types.String `tfsdk:"tld"`
	DomainPuny              types.String `tfsdk:"domain_puny"`
	Status                  types.String `tfsdk:"status"`
	StatusErrorCode         types.String `tfsdk:"status_error_code"`
	StatusErrorMessage      types.String `tfsdk:"status_error_message"`
	RegistrationDate        types.String `tfsdk:"registration_date"`
	RenewalDate             types.String `tfsdk:"renewal_date"`
	TerminationDate         types.String `tfsdk:"termination_date"`
	CancelDate              types.String `tfsdk:"cancel_date"`
	TransferOutConfirmation types.Bool   `tfsdk:"transfer_out_confirmation"`
	Locked                  types.Bool   `tfsdk:"locked"`
	TenantID                types.String `tfsdk:"tenant_id"`
	CustomerID              types.String `tfsdk:"customer_id"`
}

type domainHandlesModel struct {
	Owner types.String `tfsdk:"owner"`
	Admin types.String `tfsdk:"admin"`
	Tech  types.String `tfsdk:"tech"`
	Zone  types.String `tfsdk:"zone"`
}

func domainFactsFromAPI(d contabo.DomainResponse) domainFacts {
	facts := domainFacts{
		SLD:                     types.StringValue(d.DomainDetails.Sld),
		TLD:                     types.StringValue(d.DomainDetails.Tld),
		DomainPuny:              types.StringValue(d.DomainDetails.DomainPuny),
		Status:                  types.StringValue(string(d.Status)),
		StatusErrorCode:         types.StringNull(),
		StatusErrorMessage:      types.StringNull(),
		RegistrationDate:        domainDate(d.RegistrationDate),
		RenewalDate:             domainDate(d.RenewalDate),
		TerminationDate:         domainDate(d.TerminationDate),
		CancelDate:              domainDate(d.CancelDate),
		TransferOutConfirmation: types.BoolValue(d.TransferOutConfirmation),
		Locked:                  types.BoolValue(d.Locked),
		TenantID:                types.StringValue(d.TenantId),
		CustomerID:              types.StringValue(d.CustomerId),
	}
	if d.StatusError != nil {
		facts.StatusErrorCode = types.StringPointerValue(d.StatusError.Code)
		facts.StatusErrorMessage = types.StringPointerValue(d.StatusError.Message)
	}
	return facts
}

func domainHandlesFromAPI(h contabo.DomainHandles) *domainHandlesModel {
	return &domainHandlesModel{
		Owner: types.StringValue(h.Owner), Admin: types.StringValue(h.Admin),
		Tech: types.StringValue(h.Tech), Zone: types.StringValue(h.Zone),
	}
}

// domainDate treats a date at or before 1970 as none. The description demands
// a cancel date even of a domain that nobody has cancelled and does not say
// what is sent then; null decodes to the year 1.
func domainDate(t time.Time) types.String {
	if t.Unix() <= 0 {
		return types.StringNull()
	}
	return types.StringValue(t.Format(time.RFC3339))
}

// domainCancelled looks at the date as well as at the status, because a
// cancelled domain works until the end of its term and the description does
// not say whether its status changes before that.
func domainCancelled(d contabo.DomainResponse) bool {
	return d.Status == contabo.DomainResponseStatusCancelled || !domainDate(d.CancelDate).IsNull()
}

func fetchDomain(ctx context.Context, client *contabo.ClientWithResponses, name string) (contabo.DomainResponse, error) {
	reply, err := client.RetrieveDomainWithResponse(ctx, name, &contabo.RetrieveDomainParams{})
	if err != nil {
		return contabo.DomainResponse{}, err
	}
	return one(reply.JSON200, func(e *contabo.DomainFindResponse) []contabo.DomainResponse { return e.Data })
}

// domainName allows letters of any script, because the description knows
// domains with a separate "puny" form. Capital letters are refused: a registry
// answers in small ones, and the name is what OpenTofu finds the domain by.
var domainName = regexp.MustCompile(`^([^\s./?#%\p{Lu}]+\.)+[^\s./?#%\p{Lu}]{2,}$`)

func domainNameRules() []validator.String {
	return []validator.String{stringvalidator.RegexMatches(domainName,
		"must be a domain name in small letters without a dot at the end, for example example.com")}
}

// domainText turns an optional field into an attribute. Contabo may leave an
// unset field out or send it empty; both mean "not set".
func domainText[T ~string](v *T) types.String {
	if v == nil || *v == "" {
		return types.StringNull()
	}
	return types.StringValue(string(*v))
}
