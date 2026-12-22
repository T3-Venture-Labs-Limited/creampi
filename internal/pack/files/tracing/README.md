# Tracing

A Langfuse trace for every turn. This is the [Langfuse plugin for Pi](https://github.com/langfuse/pi-observability-plugin)
0.1.2 (MIT, see LICENSE) with changes from its fork, https://github.com/deestax/pi-observability-plugin: more complete
traces, who wrote a prompt, subagents under the turn that started them. creampi loads it only when Langfuse keys are set.

Changed here: `src/stock-subagents.ts` also finds the pi-subagents that is installed beside it.
