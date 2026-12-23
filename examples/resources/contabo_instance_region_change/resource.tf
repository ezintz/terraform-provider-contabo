data "contabo_instance_region_change_check" "web" {
  instance_id = 12345
}

# Opens a support ticket at Contabo. Make a backup first: the move may erase the disk.
resource "contabo_instance_region_change" "web" {
  instance_id = 12345
  region      = "US-east"
  method      = "installation"

  lifecycle {
    precondition {
      condition     = data.contabo_instance_region_change_check.web.allowed
      error_message = "Contabo refuses the move: ${join(", ", data.contabo_instance_region_change_check.web.errors)}"
    }
  }
}
