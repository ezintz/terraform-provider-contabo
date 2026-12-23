# Applying this places an order that Contabo bills.
resource "contabo_object_storage" "backup" {
  region                   = "EU"
  display_name             = "backup"
  total_purchased_space_tb = 0.25

  # Lets Contabo buy more space by itself, at a cost, up to 1 TB.
  auto_scaling = {
    state         = "enabled"
    size_limit_tb = 1
  }

  # Destroying the storage cancels it, and its data is lost at the end of the
  # term.
  lifecycle {
    prevent_destroy = true
  }
}
