Feature: source-check
  `tu-agent docs check` reads docs/wiki/source/ and lists every mistake in its structure.
  Examples use a fictional repo "acme/orders" with one process, "checkout".

  @s1
  Scenario: A correct source passes and nothing is written
    Given the process "checkout" has a root diagram, one inner diagram and no mistakes
    And it has a "stop" step without a way out, an "end" step without a citation, and an arrow with lane 2
    When I run "tu-agent docs check"
    Then the exit code is 0
    And no file in the repo was created or changed

  @s2
  Scenario: All mistakes are listed in one run
    Given step "checkout/checkout/pay" has no actor and step "checkout/checkout/ship" has no citation
    When I run "tu-agent docs check"
    Then the exit code is not 0
    And the output has one line for "checkout/checkout/pay" and one line for "checkout/checkout/ship"

  @s3
  Scenario Outline: A broken structure is rejected
    Given the source has this mistake: <mistake>
    When I check the source
    Then there is exactly one problem and its location is "<location>"

    Examples:
      | mistake                                                   | location               |
      | two steps have the id "pay"                               | checkout/checkout/pay  |
      | an arrow goes from "pay" to a missing step "gone"         | checkout/checkout/pay  |
      | step "pay" opens a missing inner diagram "refund"         | checkout/checkout/pay  |
      | action "pay" has no arrow going out                       | checkout/checkout/pay  |
      | "pay" and "ship" are both in row 2, column 0              | checkout/checkout/ship |
      | no step opens the inner diagram "refund"                  | checkout/refund        |
      | a rule links to the missing step "checkout/checkout/gone" | index.json             |
      | the file "chekout.json" is not listed in index.json       | chekout.json           |

  @s4
  Scenario Outline: A value outside the allowed list is rejected
    Given step "pay", its arrow or its diagram uses the <field> "<value>"
    When I check the source
    Then one problem names "<value>" and says which values are valid or where to find them

    Examples:
      | field         | value      |
      | icon          | rocketship |
      | actor         | nobody     |
      | kind          | loop       |
      | route         | diagonal   |
      | lane          | 3          |
      | example tone  | angry      |
      | colour family | pinkish    |

  @s5
  Scenario: Every misspelled field is reported
    Given "checkout.json" has the unknown fields "sumary" and "warnnig" in two different steps
    When I check the source
    Then the problems name "sumary" with its step and "warnnig" with its step

  @s6
  Scenario Outline: An arrow that passes behind another step is rejected
    Given an arrow <arrow> and another step in row <row>, column <column>
    When I check the source
    Then one problem names the arrow and the step it passes behind

    Examples:
      | arrow                                           | row | column |
      | "down" from row 0 to row 2, both in column 0    | 1   | 0      |
      | "elbow" from row 1, column 1 to row 3, column 0 | 3   | 1      |
      | "left" from row 2, column 1 to row 0, column 0  | 2   | 0      |
      | "right" from row 1, column 0 to row 4, column 0 | 4   | 1      |

  @s7
  Scenario Outline: A place that cannot be checked gives a clear error
    Given <place>
    When I run "tu-agent docs check"
    Then the exit code is not 0
    And the error contains "<text>"

    Examples:
      | place                                          | text             |
      | a git repo without the folder docs/wiki/source | docs/wiki/source |
      | a folder that is not inside a git repo         | git              |

  @s8
  Scenario: The MCP tool gives the same answer as the command
    Given a source with two mistakes
    When Claude calls the MCP tool "docs_check"
    Then the result lists the same two problems as "tu-agent docs check"
