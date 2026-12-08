// Test extension: adds 2,000 characters to the system prompt, as another extension would, so a test can
// check that the sizes the companion reports count what is added after it; and a tool whose description
// holds a marker, so a test can check that no text of a tool's declaration is kept.
export default function (pi: any) {
	pi.on("before_agent_start", async (event: any) => ({ systemPrompt: event.systemPrompt + "\n\n" + "A".repeat(2000) }));
	pi.registerTool({
		name: "ctx_marker_tool",
		label: "Marker",
		description: "CTX-MARKER-IN-A-TOOL-DESCRIPTION: this tool does nothing.",
		parameters: { type: "object", properties: {} },
		async execute() {
			return { content: [{ type: "text", text: "ok" }], details: {} };
		},
	});
}
