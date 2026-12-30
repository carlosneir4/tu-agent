Feature: usage-and-tests
  For a step that names a function (its symbol), find who uses it and which tests cover it.
  Two sources are joined: the code graph (stored links between functions) and a text search.

  @s1
  Scenario: Calls missed by the graph are added by the text search
    Given the graph knows that "Checkout" calls "Pay"
    And the variable "payCmd" holds a function literal that also calls "Pay(", which the graph does not know
    When I look up who uses "Pay"
    Then the result is "Checkout" and "payCmd", each listed once
    And only "payCmd" is marked as found by text match

  @s2
  Scenario Outline: Text that is not a use is ignored
    Given the only text match for "Pay(" is <match>
    When I look up who uses "Pay"
    Then the result is empty

    Examples:
      | match                               |
      | a call inside "orders/pay_test.go"  |
      | a comment "// Pay( is safe"         |
      | the definition "func Pay("          |
      | a call to "Repay("                  |
      | a call in a file git does not track |

  @s3
  Scenario: Authored tests and graph tests are joined without repeats
    Given the author lists "TestPayTwice" for step "pay"
    And the graph links "TestPayTwice" and "TestPayRefused" to "Pay"
    When I look up the tests of step "pay"
    Then "TestPayTwice" appears once, with its authored title
    And "TestPayRefused" appears once, as a related test

  @s4
  Scenario Outline: When the graph cannot answer, text search is used and the user is told
    Given <situation>
    When I look up who uses "Pay"
    Then the result has the callers found by text search
    And a notice says that only text search was used
    And no graph database was created

    Examples:
      | situation                                                                 |
      | the repo has no graph database                                            |
      | the graph has no file with the extension of the file that the step cites  |

  @s5
  Scenario: A repeated function name uses the function that the step cites
    Given "Run" is defined in "orders/job.go" and in "stock/job.go", with different graph callers
    When I ask the graph about "Run" for a step that cites "orders/job.go"
    Then the graph callers are only those of the function in "orders/job.go"

  @s6
  Scenario: A symbol that does not exist gives a warning
    Given step "checkout/checkout/pay" names the symbol "Payy", which is not in the code
    When I look up its usage
    Then a warning names the step and "Payy"
