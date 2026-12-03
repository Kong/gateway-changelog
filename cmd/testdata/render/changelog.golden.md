## Changelog - Kong AI Gateway 2.4.0


### Performance
#### Core

- Improved the performance of an example operation by skipping unnecessary work.
 [#103](https://github.com/Kong/kong/pull/103)
 [KAG-0002](https://konghq.atlassian.net/browse/KAG-0002) [FTI-0003](https://konghq.atlassian.net/browse/FTI-0003)

### Breaking Changes
#### Plugin

- **example-plugin**: Changed the default of `example_option` to `true`. Set it to `false` to keep the previous behavior.
 [#104](https://github.com/Kong/kong/pull/104)
 [AG-0004](https://konghq.atlassian.net/browse/AG-0004)


### Dependencies
#### Core

- Bumped the bundled example-lib to 1.2.3.
 [#901](https://github.com/Kong/kong/pull/901) [#902](https://github.com/Kong/kong/pull/902)

#### Default

- Updated the example build tooling to 4.5.6.
 [#102](https://github.com/Kong/kong/pull/102)
 [KAG-0001](https://konghq.atlassian.net/browse/KAG-0001)

### Features
#### PDK

- Added an example function to the PDK.
 [#105](https://github.com/Kong/kong/pull/105)

#### Plugin

- **sample-plugin**: Added support for an example option.
 [#109](https://github.com/Kong/kong/pull/109)
 [AG-0008](https://konghq.atlassian.net/browse/AG-0008)

### Fixes
#### Plugin

- **demo-plugin**:
- Fixed an example value not being resolved.
- Added support for nested example fields.
 [#110](https://github.com/Kong/kong/pull/110)
 [AG-0009](https://konghq.atlassian.net/browse/AG-0009)

- **example-plugin**: Fixed an example buffer growing without bound.
 [#111](https://github.com/Kong/kong/pull/111)
 [FTI-0010](https://konghq.atlassian.net/browse/FTI-0010)

- **sample-plugin**: Fixed an example header being ignored.
 [#112](https://github.com/Kong/kong/pull/112)
 [AG-0011](https://konghq.atlassian.net/browse/AG-0011)
#### Admin API

- Fixed an example endpoint rejecting valid requests.
 [#106](https://github.com/Kong/kong/pull/106)
 [KAG-0005](https://konghq.atlassian.net/browse/KAG-0005)
#### Portal

- Fixed an example page failing to load for signed-out users.
 [#107](https://github.com/Kong/kong/pull/107)
 [KAG-0006](https://konghq.atlassian.net/browse/KAG-0006)
#### CLI Command

- Fixed an example command exiting with an error when it succeeds.
 [#108](https://github.com/Kong/kong/pull/108)
 [KAG-0007](https://konghq.atlassian.net/browse/KAG-0007)
