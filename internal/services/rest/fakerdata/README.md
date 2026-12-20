# English response-template data

`en.json` contains modified English dictionary data from
[Datafaker 2.5.3](https://github.com/datafaker-net/datafaker/tree/2.5.3/src/main/resources/en),
distributed under the [Apache License 2.0](LICENSE). Attribution belongs to
the Datafaker contributors. Datafaker is a fork of Java Faker.

SuperMock maps provider fields to YAML paths in `sources.tsv`. The left column
uses the spelling from the [WireMock Cloud reference](https://docs.wiremock.io/response-templating/random-faker),
including `Disease.dermatolory`. A `*` path component combines choices from
sibling groups. Extraction normalizes whitespace, removes duplicate and
empty values, excludes unresolved templates and strings over 200 characters,
and retains a deterministic sample of up to 80 values per key. Probabilities
and the selection of values can differ from the upstream provider.

To regenerate, use Python 3.10+ with PyYAML 6.0.3 and the
[Datafaker source archive](https://repo.maven.apache.org/maven2/net/datafaker/datafaker/2.5.3/datafaker-2.5.3-sources.jar).
Run `python generate.py path/to/datafaker-2.5.3-sources.jar` here.
The script verifies the archive SHA-256 before reading it. Only `en.json`
is needed at build time. Include this attribution and LICENSE when
redistributing the data or a binary containing it.
