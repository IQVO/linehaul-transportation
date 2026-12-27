Feature: Containers of a sortation center (ADR 0021)

  Background:
    Given a sortation center "sc-1"
    And a delivery station "ds-1"
    And a line-haul departure "lh-1" today from "sc-1" to "ds-1"
    And the planner publishes the sort plan of "sc-1" sending "ds-1" to departure "lh-1"

  Scenario: A cage is opened, scanned and closed with its manifest
    When the operator opens the cage "a" at "sc-1" for station "ds-1"
    And the operator scans "TN1" into the cage "a"
    And the operator scans "TN2" into the cage "a"
    And the operator closes the cage "a"
    Then the command succeeds
    And the last command published the event "ContainerClosed"
    And the cage "a" is "CLOSED" with the manifest "TN1,TN2"

  Scenario: A repeated scan changes nothing
    Given the operator opens the cage "a" at "sc-1" for station "ds-1"
    And the operator scans "TN1" into the cage "a"
    When the operator scans "TN1" into the cage "a"
    Then the command succeeds
    And no event was published by the last command
    And the cage "a" is "OPEN" with the manifest "TN1"

  Scenario: A package of unknown destination is accepted
    Given the operator opens the cage "a" at "sc-1" for station "ds-1"
    When the operator scans "TN-UNKNOWN" into the cage "a"
    Then the command succeeds
    And the cage "a" is "OPEN" with the manifest "TN-UNKNOWN"

  Scenario: An empty cage is not closed
    Given the operator opens the cage "a" at "sc-1" for station "ds-1"
    When the operator closes the cage "a"
    Then the command is refused with "container-empty"
    And the cage "a" is "OPEN" with the manifest ""

  Scenario: A package is in one cage at a time
    Given the operator opens the cage "a" at "sc-1" for station "ds-1"
    And the operator opens the cage "b" at "sc-1" for station "ds-1"
    And the operator scans "TN1" into the cage "a"
    When the operator scans "TN1" into the cage "b"
    Then the command is refused with "package-already-contained"

  Scenario: A station without a sort plan entry has no cage
    Given a delivery station "ds-2"
    When the operator opens the cage "a" at "sc-1" for station "ds-2"
    Then the command is refused with "no-sort-plan-entry"
