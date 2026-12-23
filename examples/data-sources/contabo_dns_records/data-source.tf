data "contabo_dns_records" "mx" {
  zone_name = "example.com"
  search    = "MX"
}

# The numbers records are imported by.
output "mx_record_ids" {
  value = { for record in data.contabo_dns_records.mx.records : record.data => record.id }
}
