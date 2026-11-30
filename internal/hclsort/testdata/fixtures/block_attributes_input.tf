resource "example" "main" {
  name     = "main"
  for_each = local.items
  count    = 1

  lifecycle {
    prevent_destroy       = true
    create_before_destroy = true
  }

  # Comment of tags
  tags = {
    z = 1
    a = 2
  }
  location = "eu" # line comment

  dynamic "rule" {
    for_each = var.rules
    content {
      to   = rule.value.to
      from = rule.value.from
    }
  }
  zone  = "b"
  alias = "a"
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
