# Java Faker dictionaries for OpenAPI

The English YAML resources in [DiUS/java-faker](https://github.com/DiUS/java-faker/tree/a8b8ff0acc6fcc629d08a3a9952f83be56a9a3c3/src/main/resources/en)
are the data source linked from the [WireMock Cloud OpenAPI guide](https://docs.wiremock.io/openAPI/swagger).
Copyright 2014 DiUS Computing. See the original [notice](LICENSE) and the
[Apache 2.0 license](../fakerdata/LICENSE), also shipped in the Docker image
under `/usr/share/licenses/datafaker/LICENSE`.

SuperMock converts all 165 English files to two embedded JSON resources.
The conversion flattens paths, resolves local and cross-provider references
to absolute names, expands plate ranges, converts byte arrays to Unicode,
normalizes tabs, removes empty choices and supplies AE for the empty
United Arab Emirates entry. The local generator composes phrases, fills masks
and supplies the SSN referenced by `id_number.valid`. Named WireMock overrides
keep their existing behavior. Data such as `bank.iban_details.de.bban_pattern`
describes the pattern itself.

To regenerate, download the [pinned source ZIP](https://codeload.github.com/DiUS/java-faker/zip/a8b8ff0acc6fcc629d08a3a9952f83be56a9a3c3)
and run `python generate.py path/to/java-faker.zip` from this directory
with Python 3.10+ and PyYAML 6.0.3. The script verifies the SHA-256 digest
and checks all references for missing targets, cycles and excessive nesting.
The server needs neither a JVM nor runtime access to the upstream repository.
