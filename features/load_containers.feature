Feature: Loading a container onto a load (ADR 0021)

  Background:
    Given a sortation center "sc-1"
    And a delivery station "ds-1"
    And a delivery station "ds-2"
    And a line-haul departure "lh-1" today from "sc-1" to "ds-1"

  Scenario: One scan loads every package of a cage
    Given the planner publishes the sort plan of "sc-1" sending "ds-1" to departure "lh-1"
    And a closed cage "a" at "sc-1" for station "ds-1" with "TN1,TN2"
    And I open the load "L" on the departure "lh-1"
    When the operator loads the cage "a" onto the load "L"
    Then the command succeeds
    And the last command published the event "ContainerLoaded"
    And the load "L" lists the packages "TN1,TN2" from the cages "a"
    And the departure "lh-1" has 2 packages booked
    And the cage "a" is "LOADED" with the manifest "TN1,TN2"

  Scenario: The packages of a cage leave with the load
    Given the planner publishes the sort plan of "sc-1" sending "ds-1" to departure "lh-1"
    And a closed cage "a" at "sc-1" for station "ds-1" with "TN1,TN2"
    And I open the load "L" on the departure "lh-1"
    And the operator loads the cage "a" onto the load "L"
    And the load "L" is closed
    When I dispatch the load "L"
    Then the command succeeds
    And the last LoadDeparted of "L" lists "TN1,TN2"

  Scenario: A cage over capacity adds no package
    Given a line-haul departure "lh-2" today from "sc-1" to "ds-1" with room for 1
    And the planner publishes the sort plan of "sc-1" sending "ds-1" to departure "lh-2"
    And a closed cage "a" at "sc-1" for station "ds-1" with "TN1,TN2"
    And I open the load "L" on the departure "lh-2"
    When the operator loads the cage "a" onto the load "L"
    Then the command is refused with "load-over-capacity"
    And the load "L" lists the packages "" from the cages ""
    And the departure "lh-2" has 0 packages booked
    And the cage "a" is "CLOSED" with the manifest "TN1,TN2"

  Scenario: A load that does not serve the station refuses the cage
    Given the planner publishes the sort plan of "sc-1" sending "ds-2" to departure "lh-1"
    And a line-haul departure "lh-2" today from "sc-1" to "ds-1"
    And a closed cage "a" at "sc-1" for station "ds-2" with "TN1"
    And I open the load "L" on the departure "lh-2"
    When the operator loads the cage "a" onto the load "L"
    Then the command is refused with "container-destination-mismatch"
    And the load "L" lists the packages "" from the cages ""

  Scenario: A package in a cage is not scanned onto a load on its own
    Given the planner publishes the sort plan of "sc-1" sending "ds-1" to departure "lh-1"
    And a closed cage "a" at "sc-1" for station "ds-1" with "TN1"
    And I open the load "L" on the departure "lh-1"
    When the package "TN1" is added to the load "L"
    Then the command is refused with "package-already-contained"

  Scenario: Without a sort plan a load behaves as before
    Given I open the load "L" on the departure "lh-1"
    When the package "TN1" is added to the load "L"
    Then the command succeeds
    And the load "L" lists the packages "TN1" from the cages ""
    And the departure "lh-1" has 1 packages booked
