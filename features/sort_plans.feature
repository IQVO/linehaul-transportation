Feature: Sort plans of a sortation center (ADR 0021)

  Background:
    Given a sortation center "sc-1"
    And a delivery station "ds-1"
    And a line-haul departure "lh-1" today from "sc-1" to "ds-1"
    And a line-haul departure "lh-2" today from "sc-1" to "ds-1"

  Scenario: The planner publishes a plan
    When the planner publishes the sort plan of "sc-1" sending "ds-1" to departure "lh-1"
    Then the command succeeds
    And the last command published the event "SortPlanPublished"
    And the sort plan of "sc-1" is at revision 1 and sends "ds-1" to departure "lh-1"

  Scenario: Replacing a plan bumps its revision
    Given the planner publishes the sort plan of "sc-1" sending "ds-1" to departure "lh-1"
    When the planner publishes the sort plan of "sc-1" sending "ds-1" to departure "lh-2"
    Then the command succeeds
    And the last command published the event "SortPlanPublished"
    And the sort plan of "sc-1" is at revision 2 and sends "ds-1" to departure "lh-2"

  Scenario: Publishing the same plan again changes nothing
    Given the planner publishes the sort plan of "sc-1" sending "ds-1" to departure "lh-1"
    When the planner publishes the sort plan of "sc-1" sending "ds-1" to departure "lh-1"
    Then the command succeeds
    And no event was published by the last command
    And the sort plan of "sc-1" is at revision 1 and sends "ds-1" to departure "lh-1"

  Scenario: A node that is not a sortation center has no plan
    When the planner publishes the sort plan of "ds-1" sending "ds-1" to departure "lh-1"
    Then the command is refused with "node-not-sortation-center"
    And there is no sort plan of "ds-1"

  Scenario: A departure of another node is refused
    Given a sortation center "sc-2"
    And a line-haul departure "lh-9" today from "sc-2" to "ds-1"
    When the planner publishes the sort plan of "sc-1" sending "ds-1" to departure "lh-9"
    Then the command is refused with "departure-not-at-node"
    And there is no sort plan of "sc-1"
