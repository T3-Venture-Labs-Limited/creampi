// A stand-in for Pi's own package, for code that asks for the running Pi by a computed name: the standalone Pi program
// answers only names it can read in the source. pi-subagents does so for a subagent it runs in the same process.
// creampi's companion extension puts the running Pi here before the other extensions load.
const sdk = globalThis[Symbol.for("creampi.pi-sdk")];
if (!sdk) throw new Error("the running Pi is not available: creampi's companion extension did not load");
module.exports = sdk;
