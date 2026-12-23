# The keys the name servers publish, deposited at the registry.
data "contabo_domain_dnssec_keys" "main" {
  domain = "example.com"
}

resource "contabo_domain_dnssec" "main" {
  domain      = "example.com"
  dnssec_keys = [for key in data.contabo_domain_dnssec_keys.main.keys : key.key if key.role == "KSK"]
}
