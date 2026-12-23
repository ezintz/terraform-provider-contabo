resource "contabo_dns_record" "www" {
  zone_name = "example.com"
  name      = "www"
  type      = "A"
  data      = "192.0.2.10"
  ttl       = 3600
}

# Without a name the record is for the zone itself.
resource "contabo_dns_record" "mx" {
  zone_name = "example.com"
  type      = "MX"
  prio      = 10
  data      = "mail.example.com"
}
