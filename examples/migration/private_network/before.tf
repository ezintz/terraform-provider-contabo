resource "contabo_private_network" "backend" {
  name         = "backend"
  description  = "Web servers to database"
  region       = "EU"
  instance_ids = [contabo_instance.web.id]
}
