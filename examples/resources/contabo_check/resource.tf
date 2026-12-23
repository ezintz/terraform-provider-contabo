resource "contabo_check" "ping" {
  object_id         = "23456"
  check_template_id = 12

  # Checks again after every change of the firewall rules.
  triggers = {
    rules = filesha256("firewall.json")
  }

  timeouts {
    create = "10m"
  }

  lifecycle {
    postcondition {
      condition     = self.status == "successful"
      error_message = "The server failed Contabo's check: ${self.note}"
    }
  }
}
