# The firewalls one server is on.
data "contabo_firewalls" "of_web" {
  instance_ids = [100001]
}
