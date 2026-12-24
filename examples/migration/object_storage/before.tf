resource "contabo_object_storage" "backup" {
  region                   = "EU"
  display_name             = "backup"
  total_purchased_space_tb = 0.5

  auto_scaling {
    state         = "enabled"
    size_limit_tb = 1
  }
}
