Feature: out-of-date
  A fingerprint is a hash (a short code computed from the text) of the cited code.
  It is saved when the step is first built, and only `tu-agent docs accept` may replace it.

  @s1
  Scenario: A new step gets its first fingerprint
    Given step "checkout/checkout/pay" has one citation and no fingerprint
    When missing fingerprints are recorded
    Then fingerprints.json has one entry for that citation
    And "tu-agent docs status" reports 0 out-of-date steps

  @s2
  Scenario: Changed code makes the step out of date
    Given the fingerprint of step "pay" is recorded and one cited line changes
    When I run "tu-agent docs status"
    Then the output lists only "checkout/checkout/pay" with the file "orders/pay.go"
    And no file was written

  @s3
  Scenario: Recording never hides an out-of-date step
    Given step "pay" is out of date and step "ship" has no fingerprint
    When missing fingerprints are recorded
    Then "ship" has a fingerprint
    And "pay" keeps its old fingerprint and is still out of date

  @s4
  Scenario Outline: A change that keeps the cited code is ignored
    Given the fingerprint of step "pay" is recorded
    When <change>
    Then step "pay" is not out of date

    Examples:
      | change                                        |
      | 20 lines are added above the cited code       |
      | the file changes from LF to CRLF line endings |

  @s5
  Scenario: Deleted code is reported and does not stop status
    Given the fingerprint of step "pay" is recorded and the cited text is deleted from the file
    When I run "tu-agent docs status"
    Then the exit code is 0
    And the output says that the cited text of "checkout/checkout/pay" was not found

  @s6
  Scenario: Editing a citation does not count as a review
    Given step "pay" has a fingerprint
    When its citation is changed to point at different code and missing fingerprints are recorded
    Then step "pay" is out of date

  @s7
  Scenario Outline: Accept refreshes only what was named
    Given steps "checkout/checkout/pay", "checkout/refund/start" and "stock/stock/count" are out of date
    When I run "tu-agent docs accept <target>"
    Then the steps still out of date are <remaining>

    Examples:
      | target                | remaining                                |
      | checkout/checkout/pay | checkout/refund/start, stock/stock/count |
      | checkout              | stock/stock/count                        |

  @s8
  Scenario Outline: Accept refuses a step it cannot verify
    Given <situation>
    When I run "tu-agent docs accept checkout/checkout/pay"
    Then the exit code is not 0
    And fingerprints.json is unchanged

    Examples:
      | situation                                  |
      | the process has no step "pay"              |
      | the cited text of "pay" is not in the file |

  @s9
  Scenario: A damaged fingerprint file is never replaced silently
    Given fingerprints.json contains git merge conflict markers
    When missing fingerprints are recorded
    Then an error names fingerprints.json
    And the file is unchanged

  @s10
  Scenario: The MCP tools do the same as the commands
    Given only step "checkout/checkout/pay" is out of date
    When Claude calls "docs_accept" with "checkout/checkout/pay" and then "docs_status"
    Then "docs_status" reports 0 out-of-date steps
