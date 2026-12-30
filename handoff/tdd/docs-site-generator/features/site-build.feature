Feature: site-build
  `tu-agent docs build` runs the check and writes a website that opens from disk.

  @s1
  Scenario: The site is complete and needs no network
    Given a source with no problems
    When I run "tu-agent docs build"
    Then docs/wiki/ has the page, data, viewer, styles, icons, fonts and both licence texts
    And every file loaded by index.html or a style sheet is a relative path that exists in docs/wiki/

  @s2
  Scenario: One problem stops the whole build
    Given an existing site and a source where step "pay" has no actor
    When I run "tu-agent docs build"
    Then the exit code is not 0
    And no file in docs/wiki/ changed, including fingerprints.json

  @s3
  Scenario: The same input gives the same bytes
    Given a site was built and nothing changed
    When I run "tu-agent docs build" again
    Then every file in docs/wiki/ has the same bytes as before

  @s4
  Scenario: Authored text and code cannot become page code
    Given the project title, a step summary and a cited line contain "</script><img src=x onerror=alert(1)>"
    When I run "tu-agent docs build"
    Then data.js contains no "<" character and its data gives back the original text
    And the title in index.html is escaped and the page's content policy forbids inline scripts

  @s5
  Scenario: Files that the tool does not own are kept
    Given docs/wiki/ contains "notes.md", written by a person
    When I run "tu-agent docs build"
    Then "notes.md" has the same bytes as before

  @s6
  Scenario: A page that this tool did not create is not overwritten
    Given docs/wiki/index.html exists and was written by a person
    When I run "tu-agent docs build"
    Then the error names docs/wiki/index.html
    And nothing in docs/wiki/ changed

  @s7
  Scenario: An out-of-date step is built and marked
    Given the cited code of step "pay" changed after its fingerprint was recorded
    When I run "tu-agent docs build"
    Then the exit code is 0
    And in the site data only step "pay" is marked as out of date

  @s8
  Scenario: The output has no private information about the machine
    Given the origin remote contains the password "example-pass"
    When I run "tu-agent docs build"
    Then no written file contains "example-pass" or the absolute path of the repo

  @s9
  Scenario: A repo with no written process still gets a home page
    Given index.json lists 3 processes and none has a file
    When I run "tu-agent docs build"
    Then the exit code is 0
    And the site data lists the 3 processes as not written yet

  @s10
  Scenario: The MCP tool builds the same site
    Given a source with no problems
    When Claude calls the MCP tool "docs_build"
    Then docs/wiki/ has the same bytes as after "tu-agent docs build"
