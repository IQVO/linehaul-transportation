Feature: Misroutes at a sortation center (ADR 0021)

  Background:
    Given a sortation center "sc-1"
    And a delivery station "ds-1"
    And a delivery station "ds-2"
    And a line-haul departure "lh-1" today from "sc-1" to "ds-1"
    And a line-haul departure "lh-2" today from "sc-1" to "ds-2"

  Scenario: A package scanned into the wrong cage is refused and recorded
    Given the planner publishes the sort plan of "sc-1" sending "ds-1" to departure "lh-1"
    And the label of "TN1" names the station "ds-2"
    And the operator opens the cage "a" at "sc-1" for station "ds-1"
    When the operator scans "TN1" into the cage "a"
    Then the command is refused with "package-misrouted"
    And the last command published the event "PackageMisrouted"
    And the cage "a" is "OPEN" with the manifest ""
    And 1 misroutes are recorded

  Scenario: A direct scan onto the load of another departure is refused
    Given the planner publishes the sort plan of "sc-1" sending "ds-2" to departure "lh-2"
    And the label of "TN1" names the station "ds-2"
    And I open the load "L" on the departure "lh-1"
    When the package "TN1" is added to the load "L"
    Then the command is refused with "package-misrouted"
    And the last command published the event "PackageMisrouted"
    And the load "L" lists the packages "" from the cages ""
    And the departure "lh-1" has 0 packages booked
    And 1 misroutes are recorded

  Scenario: Without a sort plan nothing is checked
    Given the label of "TN1" names the station "ds-2"
    And I open the load "L" on the departure "lh-1"
    When the package "TN1" is added to the load "L"
    Then the command succeeds
    And the load "L" lists the packages "TN1" from the cages ""
    And 0 misroutes are recorded

  Scenario: A package of unknown destination is not checked
    Given the planner publishes the sort plan of "sc-1" sending "ds-2" to departure "lh-2"
    And I open the load "L" on the departure "lh-1"
    When the package "TN1" is added to the load "L"
    Then the command succeeds
    And 0 misroutes are recorded
