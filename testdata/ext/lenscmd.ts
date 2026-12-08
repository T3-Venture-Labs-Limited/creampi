// Test extension: a stand-in for pi-lens' /lens-health that reports with
// ctx.ui.notify, like the real command does.
export default function (pi: any) {
	pi.registerCommand("lens-health", {
		description: "fake lens health",
		handler: async (_args: string, ctx: any) => {
			ctx.ui.notify("lens health: 3 tools ok", "info");
			ctx.ui.notify("LSP: gopls ready", "info");
		},
	});
}
