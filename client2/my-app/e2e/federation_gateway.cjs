// SUPERMOCK_APOLLO_TEST_DIR points to a test installation of @apollo/gateway,
// @apollo/server and graphql. The application itself has no Apollo dependency.
const { createRequire } = require("node:module");
const { join } = require("node:path");
const assert = require("node:assert/strict");
const fromTest = createRequire(join(process.env.SUPERMOCK_APOLLO_TEST_DIR, "package.json"));
const { ApolloServer } = fromTest("@apollo/server");
const { ApolloGateway, IntrospectAndCompose } = fromTest("@apollo/gateway");

async function main() {
    const [catalog, reviews, access, cart] = process.argv.slice(2);
    const gateway = new ApolloGateway({
        supergraphSdl: new IntrospectAndCompose({subgraphs: [
            {name: "catalog", url: catalog}, {name: "reviews", url: reviews}
        ]})
    });
    const server = new ApolloServer({gateway});
    try {
        const response = await server.executeOperation({query: "{ featured { sku title score } }"});
        assert.equal(response.body.kind, "single");
        const result = response.body.singleResult;
        assert.equal(result.errors, undefined, JSON.stringify(result.errors));
        assert.deepEqual({...result.data.featured}, {sku: "P42", title: "Atlas", score: 7});
        console.log("Apollo Gateway composed both subgraphs and joined their product fields.");
    } finally {
        await server.stop();
    }

    // Gateway cannot execute the SECURITY features of these supergraphs.
    // Check SDL composition separately, then send a router-style entity fetch.
    if (access && cart) {
        const { composeServices } = fromTest("@apollo/composition");
        const { parse } = fromTest("graphql");
        async function query(url, operation, variables) {
            const response = await fetch(url, {
                method: "PATCH",
                headers: { "Content-Type": "application/json" },
                body: JSON.stringify({query: operation, variables})
            });
            const body = await response.text();
            assert.equal(response.status, 200, body);
            return JSON.parse(body).data;
        }
        for (const [name, url, expected] of [["access", access, "@requiresScopes"], ["cart", cart, "@fed__fromContext"]]) {
            const { _service: { sdl } } = await query(url, "{ _service { sdl } }");
            assert.ok(sdl.includes(expected), sdl);
            const result = composeServices([{name, typeDefs: parse(sdl)}]);
            assert.ok(result.supergraphSdl, result.errors?.map(error => error.message).join("\n"));
        }
        const result = await query(cart,
            'query P($unit:String){_entities(representations:[{__typename:"Price",id:"A"}]){... on Price{id amount(unit:$unit)}}}',
            {unit:"EUR"});
        assert.deepEqual(result._entities, [{id:"A", amount:20}]);
        console.log("Apollo composed the access and context schemas. The entity fetch succeeded.");
    }
}
main().catch(error => { console.error(error); process.exitCode = 1; });
