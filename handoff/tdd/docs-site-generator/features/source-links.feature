Feature: source-links
  Links go from the site to the code on the web host, at the commit used for the build.

  @s1
  Scenario Outline: The web address comes from the origin remote, without credentials
    Given the origin remote is "<remote>" and the commit is "abc123"
    When I make the link for "order docs/pay.go", line 8
    Then the link is "<link>"

    Examples:
      | remote                                                 | link                                                                             |
      | https://github.com/acme/orders.git                     | https://github.com/acme/orders/blob/abc123/order%20docs/pay.go#L8                |
      | git@github.com:acme/orders.git                         | https://github.com/acme/orders/blob/abc123/order%20docs/pay.go#L8                |
      | https://user:example@github.com/acme/orders            | https://github.com/acme/orders/blob/abc123/order%20docs/pay.go#L8                |
      | ssh://git@gitlab.acme.example:2222/shop/api/orders.git | https://gitlab.acme.example/shop/api/orders/-/blob/abc123/order%20docs/pay.go#L8 |

  @s2
  Scenario Outline: An unusable remote gives plain text, not a wrong link
    Given the origin remote is <remote>
    When I make the link for "orders/pay.go", line 8
    Then the link is empty and there is no error

    Examples:
      | remote                                 |
      | not set                                |
      | the local folder "/srv/git/orders.git" |
      | "git@github-work:acme/orders.git"      |
      | "https://code.acme.example/orders.git" |

  @s3
  Scenario: Uncommitted changes in a cited file give a warning
    Given the cited file "orders/pay.go" and the uncited file "README.md" have uncommitted changes
    When I collect the link warnings
    Then there is one warning and it names only "orders/pay.go"

  @s4
  Scenario Outline: A commit that readers cannot open gives a warning
    Given the current commit is <state> and no cited file has changes
    When I collect the link warnings
    Then the number of warnings is <warnings>

    Examples:
      | state                       | warnings |
      | on the branch "origin/main" | 0        |
      | not on any remote branch    | 1        |
