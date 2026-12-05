resource "example" "main" {
  count    = 1
  for_each = local.items
  name     = "main"

  lifecycle {
    create_before_destroy = true
    prevent_destroy       = true
  }

  location = "eu" # line comment
  # Comment of tags
  tags = {
    z = 1
    a = 2
  }

  dynamic "rule" {
    for_each = var.rules
    content {
      from = rule.value.from
      to   = rule.value.to
    }
  }
  alias = "a"
  zone  = "b"
}

resource "example" "empty" {
}

resource "example" "sorted" {
  alpha = 1

  beta = 2
}

data "example" "untouched" {
  name = "data"
  id   = 1
}
