resource "contabo_object_storage" "backup" {
  region                   = "EU"
  display_name             = "backup"
  total_purchased_space_tb = 0.5

  auto_scaling = {
    state         = "enabled"
    size_limit_tb = 1
  }

  # Refuses any plan that would cancel the storage.
  lifecycle {
    prevent_destroy = true
  }
}

import {
  to = contabo_object_storage.backup
  id = "4a6f95be-2ac0-4e3c-8eed-0dc67afed640"
}
