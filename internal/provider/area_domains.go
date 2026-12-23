package provider

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// Domain registrations and the contact handles they need.
func domainObjects() objects {
	return objects{
		resources: []func() resource.Resource{
			newDomainResource, newDomainHandleResource, newDomainDNSSECResource,
			newDomainAuthCodeResource, newDomainTransferOutResource,
		},
		dataSources: []func() datasource.DataSource{
			newDomainDataSource, newDomainsDataSource,
			newDomainHandleDataSource, newDomainHandlesDataSource,
			newDomainAvailabilityDataSource, newDomainSuggestionsDataSource,
			newDomainPendingActionsDataSource, newDomainDNSSECKeysDataSource,
			newDomainTLDContactRequirementsDataSource, newDomainTLDsContactRequirementsDataSource,
		},
	}
}
