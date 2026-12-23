data "contabo_dns_zones" "all" {}

output "zone_names" {
  value = data.contabo_dns_zones.all.dns_zones[*].zone_name
}
