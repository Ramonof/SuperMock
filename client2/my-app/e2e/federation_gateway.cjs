// SUPERMOCK_APOLLO_TEST_DIR points to a test installation of @apollo/gateway,
// @apollo/server and graphql. The application itself has no Apollo dependency.
const { createRequire } = require("node:module");
const { join } = require("node:path");
const assert = require("node:assert/strict");
const fromTest = createRequire(join(process.env.SUPERMOCK_APOLLO_TEST_DIR, "package.json"));
const { ApolloServer } = fromTest("@apollo/server");
const { ApolloGateway, IntrospectAndCompose } = fromTest("@apollo/gateway");

async function main() {
    const [catalog, reviews] = process.argv.slice(2);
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
}
main().catch(error => { console.error(error); process.exitCode = 1; });
