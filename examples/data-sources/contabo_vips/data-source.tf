# The addresses that are on no server.
data "contabo_vips" "free" {
  resource_type = "null"
}
