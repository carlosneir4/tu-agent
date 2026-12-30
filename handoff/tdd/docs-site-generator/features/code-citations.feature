Feature: code-citations
  A citation is a pointer to code: a file, one exact piece of text to find, and how many lines to show.
  `tu-agent docs check` now compares every citation with the real files.

  @s1
  Scenario Outline: A file that must not be published is rejected
    Given step "checkout/checkout/pay" cites <file>
    When I check the source
    Then one problem names the step and the cited path
    And the output has no content of that file

    Examples:
      | file                                                    |
      | "orders/missing.go", which does not exist               |
      | "../other/pay.go", which is outside the repo            |
      | ".env", which git ignores                               |
      | "orders/new.go", which exists but is not tracked by git |
      | "orders/link.go", a tracked symbolic link to ".env"     |

  @s2
  Scenario Outline: The text to find must be on exactly one line
    Given the text "func Pay(" is on <count> lines of "orders/pay.go"
    When I check a step that cites it
    Then one problem names the step, the file and the number <count>

    Examples:
      | count |
      | 0     |
      | 2     |

  @s3
  Scenario: A citation cannot be longer than the file
    Given "orders/pay.go" has 10 lines and "func Pay(" is on line 8
    When I check a step that cites 5 lines from "func Pay("
    Then one problem says that only 3 lines are available

  @s4
  Scenario: Windows line endings and spaces in paths do not matter
    Given the tracked file "order docs/pay rules.go" uses CRLF line endings
    When I resolve a citation of 2 lines in it
    Then the check has no problems
    And the resulting code has 2 lines and no carriage return

  @s5
  Scenario: An authored test that does not exist is rejected
    Given step "pay" names the test "TestPayTwice" in "orders/pay_test.go"
    And that file only defines "TestPayTwiceFails"
    When I check the source
    Then one problem names "TestPayTwice" and "orders/pay_test.go"

  @s6
  Scenario Outline: A probable secret stops the check and is not repeated
    Given a made-up access key with the shape of a real one is in <place>
    When I check the source
    Then one problem says that the text looks like a secret and its location is "<location>"
    And the key is not in the output

    Examples:
      | place                        | location              |
      | the code cited by step "pay" | checkout/checkout/pay |
      | the summary of step "pay"    | checkout/checkout/pay |
      | a note in index.json         | index.json            |
