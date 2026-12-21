When controlling the user's Windows desktop or Android phone via `skyphone_mcp`:

- Prefer `ui_tree` and `click_element` over blind coordinate clicking whenever structured elements are available.
- Use `act_and_observe` when verifying visual changes after an action so actions and observation happen in one tool call.
- Never enter passwords, payment PINs, or secrets; pause and ask the user to complete sensitive steps manually.
- Ask the user for confirmation before irreversible actions such as deleting files, closing unsaved documents, sending messages, or clicking purchase/submit buttons.
- Remember that `screenshot` returns resized image dimensions alongside `orig_bounds`, `scale_x`, and `scale_y`; always convert image coordinates back to physical screen coordinates before calling `click` or `drag`.
