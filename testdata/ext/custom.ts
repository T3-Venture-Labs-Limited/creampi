// Test extension: /sendcustom emits a displayed custom message (live), and
// session_start sends one that only get_messages exposes (spike §1).
// Loaded by Pi itself, which supplies the API object; no imports needed.
export default function (pi: any) {
	pi.on("session_start", () => {
		pi.sendMessage({ customType: "spike-start", content: "hello-start", display: true });
	});
	pi.registerCommand("sendcustom", {
		description: "send a live custom message",
		handler: async () => {
			pi.sendMessage({ customType: "spike-live", content: "live-custom", display: true }, { triggerTurn: false });
		},
	});
}
