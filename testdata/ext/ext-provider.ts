// Test fixture: registers "extfake/ext-1", the harness's fake model reached only through an
// extension (its address is read from the profile's models.json), like any provider an extension adds.
import { readFileSync } from "node:fs";
export default function (pi: any) {
	let baseUrl = "";
	try {
		baseUrl = JSON.parse(readFileSync(process.env.PI_CODING_AGENT_DIR + "/models.json", "utf8")).providers.fake.baseUrl;
	} catch (e) {
		throw new Error("ext-provider fixture: cannot read the fake model's address from models.json: " + e);
	}
	pi.registerProvider("extfake", {
		name: "Ext Fake", baseUrl, apiKey: "fake", api: "openai-completions",
		models: [{ type: "chat", id: "ext-1", name: "ext-1", reasoning: false, input: ["text"],
			cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 }, contextWindow: 100000, maxTokens: 1000 }],
	});
}
