# Every SSH key kept at Contabo, for example to install a server with all of
# them.
data "contabo_secrets" "keys" {
  type = "ssh"
}

output "ssh_key_ids" {
  value = data.contabo_secrets.keys.secrets[*].id
}
