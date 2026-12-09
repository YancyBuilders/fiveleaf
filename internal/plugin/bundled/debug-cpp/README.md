# C and C++ Debugger

Open a workspace with `xmake.lua`, save the source, set a breakpoint and press `F5`. FiveLeaf switches the XMake project to Debug mode, builds the target and starts LLDB. If the program reaches a breakpoint, the editor opens at that line. Without a breakpoint, the program runs to completion.

Give your targets debug symbols with `add_rules("mode.debug", "mode.release")` or the project's equivalent rules. FiveLeaf uses XMake's target filename, working directory, run arguments and environment. It prefers a default binary that compiles the active source, then a default binary named after the project, then the first default binary by name.

Install XMake and `lldb-dap` on the workspace machine. On macOS, FiveLeaf can locate `lldb-dap` in the active Xcode toolchain. To select a specific target or use tools in custom locations, set `target`, `xmake` or `lldb` under **Settings → Plugins → C and C++ Debugger**. Set `program` to debug a prebuilt executable by absolute path or by path relative to the workspace.

Use a qualified target name such as `tools::inspect` when the project defines a namespace. During a build, the square toolbar button cancels the build. After launch, it runs the program to the end.
