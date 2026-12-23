# The first private network of a server requires a reinstallation, which erases it.
resource "contabo_private_network_assignment" "database" {
  private_network_id = contabo_private_network.backend.id
  instance_id        = 100001
}
