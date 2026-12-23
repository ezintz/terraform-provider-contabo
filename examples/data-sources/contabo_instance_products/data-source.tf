data "contabo_instance_products" "web" {
  instance_id = 12345
}

# Upgrades that keep the data on the disk, with their price.
output "upgrades" {
  value = {
    for p in data.contabo_instance_products.web.products : p.name => p.vs_price
    if p.live_migration_available == true
  }
}
