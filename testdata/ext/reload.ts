// Test extension: /reloadme calls ctx.reload() so the bridge must reconnect.
export default function (pi: any) {
	pi.registerCommand("reloadme", {
		description: "reload the extension runtime",
		handler: async (_args: string, ctx: any) => {
			await ctx.reload();
		},
	});
}
