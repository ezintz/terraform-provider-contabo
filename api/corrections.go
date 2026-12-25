package api

import (
	"fmt"
	"sync"

	"go.yaml.in/yaml/v3"
)

// A correction is one place where Contabo's real answers were seen to differ
// from its description. They were found by reading a real account with
// internal/tools/livecheck; the two that were not seen say
// so.
//
// They are kept apart from the description, which stays exactly as Contabo
// publishes it, so that a new download can be compared with the old one and
// the corrections still apply to it.
type correction struct {
	schema, field string
	fix           func(schema, property *yaml.Node, field string) error
}

var corrections = []correction{
	// A server or an object storage nobody has cancelled has null as its
	// cancel date. The description demands a date, and on servers also the
	// pattern "yyyy-mm-dd", which as a regular expression matches only those
	// letters, so that no date could meet it.
	{"InstanceResponse", "cancelDate", nullable},
	{"InstanceResponse", "cancelDate", without("pattern")},
	{"ListInstancesResponseData", "cancelDate", nullable},
	{"ListInstancesResponseData", "cancelDate", without("pattern")},
	{"ObjectStorageResponse", "cancelDate", nullable},
	// Not seen, because seeing them means ordering or renaming an object
	// storage: the answer to an order describes the same new storage, which
	// nobody has cancelled either, and the description gives the answer to a
	// rename the shape of the answer to a cancellation, cancel date included.
	{"CreateObjectStorageResponseData", "cancelDate", nullable},
	{"CancelObjectStorageResponseData", "cancelDate", nullable},

	// A server installed from a custom image has no application and no
	// list of SSH keys.
	{"InstanceResponse", "applicationId", nullable},
	{"InstanceResponse", "sshKeys", optional},
	{"ListInstancesResponseData", "applicationId", nullable},
	{"ListInstancesResponseData", "sshKeys", optional},

	// The products a server can change to carry its id as a text, and
	// storage servers are in a category the description does not list.
	{"InstanceProduct", "instanceId", text},
	{"InstanceProduct", "category", without("enum")},

	// Where nothing went wrong, the error message is null.
	{"ImageResponse", "errorMessage", nullable},
	{"ListImageResponseData", "errorMessage", nullable},
	{"InstanceStatusRepresentation", "errorMessage", nullable},
	{"AutoScalingTypeResponse", "errorMessage", nullable},
	{"ImageResponse", "gpu", optional},
	{"ListImageResponseData", "gpu", optional},

	// A firewall rule made without a name has null there.
	{"FirewallRuleResponse", "displayName", nullable},

	// A data centre without object storage has "" as its S3 address.
	{"DataCenterResponse", "s3Url", without("minLength")},

	// The list of secrets leaves the values out; only reading one secret
	// returns its value. A secret never changed has no date of change.
	{"SecretResponse", "value", optional},
	{"SecretResponse", "updatedAt", nullable},

	// A DNS record has null for what its type does not use: priority,
	// port, weight, flag and tag.
	{"DnsZoneRecordResponse", "prio", nullable},
	{"DnsZoneRecordResponse", "port", nullable},
	{"DnsZoneRecordResponse", "weight", nullable},
	{"DnsZoneRecordResponse", "flag", nullable},
	{"DnsZoneRecordResponse", "tag", nullable},

	// Audit logs: entries written by Contabo itself have no trace id and
	// some no user name, and an entry that changed nothing has null as its
	// changes. The two DNS logs lack the id and time of an entry, and the
	// log of zones has the name of the zone where the action should be.
	{"AssignmentAuditResponse", "traceId", nullable},
	{"InstancesAuditResponse", "traceId", nullable},
	{"ObjectStorageAuditResponse", "traceId", nullable},
	{"PrivateNetworkAuditResponse", "traceId", nullable},
	{"UserAuditResponse", "traceId", nullable},
	{"RecordAuditResponseData", "traceId", nullable},
	{"RecordAuditResponseData", "username", nullable},
	{"FirewallAuditResponse", "changes", nullable},
	{"PrivateNetworkAuditResponse", "changes", nullable},
	{"RecordAuditResponseData", "changes", nullable},
	{"RecordAuditResponseData", "id", optional},
	{"RecordAuditResponseData", "recordId", optional},
	{"RecordAuditResponseData", "timestamp", optional},
	{"ZoneAuditResponseData", "id", optional},
	{"ZoneAuditResponseData", "timestamp", optional},
	{"ZoneAuditResponseData", "action", without("enum")},
}

// keepGoType stops the client generator from turning a corrected field into a
// pointer. Reading null or nothing into a plain Go value leaves it at its zero
// value, which is what the provider wants, and the Go types stay as they were.
const keepGoType = "x-go-type-skip-optional-pointer"

func nullable(schema, property *yaml.Node, field string) error {
	if already := value(property, "nullable"); already != nil && already.Value == "true" {
		return fmt.Errorf("is nullable already")
	}
	set(property, "nullable", "true", "!!bool")
	// A field that may be missing is a pointer already and stays one.
	if required := value(schema, "required"); required != nil {
		for _, name := range required.Content {
			if name.Value == field {
				set(property, keepGoType, "true", "!!bool")
			}
		}
	}
	return nil
}

func optional(schema, property *yaml.Node, field string) error {
	required := value(schema, "required")
	if required == nil {
		return fmt.Errorf("is not required")
	}
	for i, name := range required.Content {
		if name.Value == field {
			required.Content = append(required.Content[:i], required.Content[i+1:]...)
			set(property, keepGoType, "true", "!!bool")
			return nil
		}
	}
	return fmt.Errorf("is not required")
}

func text(_, property *yaml.Node, _ string) error {
	if already := value(property, "type"); already != nil && already.Value == "string" {
		return fmt.Errorf("is a text already")
	}
	set(property, "type", "string", "!!str")
	remove(property, "format")
	return nil
}

func without(rule string) func(_, property *yaml.Node, _ string) error {
	return func(_, property *yaml.Node, _ string) error {
		if !remove(property, rule) {
			return fmt.Errorf("has no %s", rule)
		}
		return nil
	}
}

func value(mapping *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			return mapping.Content[i+1]
		}
	}
	return nil
}

func set(mapping *yaml.Node, key, to, tag string) {
	if existing := value(mapping, key); existing != nil {
		*existing = yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: to}
		return
	}
	mapping.Content = append(mapping.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: to})
}

func remove(mapping *yaml.Node, key string) bool {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			mapping.Content = append(mapping.Content[:i], mapping.Content[i+2:]...)
			return true
		}
	}
	return false
}

// Corrected returns Contabo's description as its API really answers: the
// stored description with every correction applied. The client is generated
// from this, and the tests check requests and answers against it.
//
// A correction that no longer applies is an error, so that one Contabo has
// fixed in a newer description is noticed and deleted.
var Corrected = sync.OnceValues(func() ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(Description, &doc); err != nil {
		return nil, err
	}
	schemas := doc.Content[0]
	for _, key := range []string{"components", "schemas"} {
		if schemas = value(schemas, key); schemas == nil {
			return nil, fmt.Errorf("the description has no %s", key)
		}
	}
	for _, c := range corrections {
		name := c.schema + "." + c.field
		schema := value(schemas, c.schema)
		if schema == nil {
			return nil, fmt.Errorf("correction of %s: the description has no such schema", name)
		}
		properties := value(schema, "properties")
		if properties == nil || value(properties, c.field) == nil {
			return nil, fmt.Errorf("correction of %s: the schema has no such field", name)
		}
		if err := c.fix(schema, value(properties, c.field), c.field); err != nil {
			return nil, fmt.Errorf("correction of %s: the field %w", name, err)
		}
	}
	return yaml.Marshal(&doc)
})
