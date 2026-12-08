// Test extension: /askme shows a confirm dialog and then reports the answer
// as a notification, so a test can see the whole round trip.
export default function (pi: any) {
	pi.registerCommand("askme", {
		description: "ask a yes/no question",
		handler: async (_args: string, ctx: any) => {
			const ok = await ctx.ui.confirm("Proceed?", "really go ahead");
			ctx.ui.notify(ok ? "answer:yes" : "answer:no", "info");
		},
	});
}
