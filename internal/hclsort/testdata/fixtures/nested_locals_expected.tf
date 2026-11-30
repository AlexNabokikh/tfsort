locals {
  # Lead comment of the attribute

  blank_lines = {
    alpha = {
      url = "https://alpha.example.com"
    }

    zeta = {
      url = "https://zeta.example.com"
    }
  }
  expr_key = {
    (local.z) = 1
    a         = 2
  }
  for_map = {
    for key, def in local.teams :
    key => def
  }
  list_of_maps = [
    {
      z = 1
      a = 2
    },
  ]
  merged = merge({
    z = 1
    a = 2
  }, {})
  sections = {
    # Section one
    c = 3
    d = 4
    /* Section two */
    b = 2
    # a = 1
    y = 25
    z = 26
  }
  single_line = { z = 1, a = 2 }
  strings = {
    colon : "value"
    doc  = <<-EOT
      z = {
      }
      a = 1
    EOT
    tmpl = "${var.b}-{literal}-${lookup({ z = 1, a = 2 }, "a")}"
  }
  teams = {
    analytics = { # first team
      owner       = "example"
      cost_center = "cc-1"
    }
    payments = { # second team
      owner       = "example"
      cost_center = "cc-2"
    }
    "web-platform" = {
      owner       = "example"
      cost_center = "cc-3"
    }
  }
  trailing_commas = {
    service-a = {
      write = [],
      read  = []
    },
    service-b = {
      write = [
        {
          name = "b"
          kind = "example"
        }
      ],
      read = []
    },
  }
}
