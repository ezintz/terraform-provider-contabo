# Cancelled domains are included; "cancelled" tells them apart.
data "contabo_domains" "de" {
  tld = "de"
}

output "renewing" {
  value = [for d in data.contabo_domains.de.domains : d.domain if !d.cancelled]
}
