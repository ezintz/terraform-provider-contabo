resource "contabo_dns_zone" "main" {
  zone_name = "example.com"
}

# A zone for trying things out. Destroying it deletes all its records, also those
# that are not in this configuration.
resource "contabo_dns_zone" "test" {
  zone_name     = "example.org"
  force_destroy = true
}
