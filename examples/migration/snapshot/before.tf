resource "contabo_instance_snapshot" "before_upgrade" {
  instance_id = contabo_instance.web.id
  name        = "before-upgrade"
  description = "State before the database upgrade"
}
