# Restarts the server whenever the kernel settings change.
resource "contabo_instance_restart" "web" {
  instance_id = 12345

  triggers = {
    settings = filesha256("${path.module}/sysctl.conf")
  }
}
