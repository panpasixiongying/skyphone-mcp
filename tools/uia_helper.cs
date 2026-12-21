using System;
using System.Collections.Generic;
using System.Runtime.InteropServices;
using System.Text;
using System.Windows;
using System.Windows.Automation;

// Persistent UTF-8 JSON-lines Windows UI Automation worker for skyphone-mcp.
// Compiled with built-in .NET Framework 4.x csc.exe (zero external NuGet deps).
namespace SkyphoneUIA
{
    internal static class Program
    {
        [DllImport("user32.dll")]
        private static extern IntPtr SetProcessDpiAwarenessContext(IntPtr value);

        [DllImport("user32.dll")]
        private static extern bool SetProcessDPIAware();

        [DllImport("user32.dll")]
        private static extern IntPtr GetForegroundWindow();

        private static readonly IntPtr DPI_PER_MONITOR_V2 = new IntPtr(-4);

        [STAThread]
        private static int Main()
        {
            try { SetProcessDpiAwarenessContext(DPI_PER_MONITOR_V2); }
            catch { try { SetProcessDPIAware(); } catch { } }

            Console.InputEncoding = new UTF8Encoding(false);
            Console.OutputEncoding = new UTF8Encoding(false);

            string line;
            while ((line = Console.ReadLine()) != null)
            {
                line = line.Trim();
                if (line.Length == 0) continue;
                try
                {
                    var req = MiniJson.ParseObject(line);
                    string op = MiniJson.GetStr(req, "op");
                    if (op == "ping")
                    {
                        WriteLine("{\"ok\":true,\"op\":\"ping\"}");
                    }
                    else if (op == "tree")
                    {
                        HandleTree(req);
                    }
                    else if (op == "find" || op == "invoke")
                    {
                        HandleFindOrInvoke(req, op == "invoke");
                    }
                    else
                    {
                        WriteLine("{\"ok\":false,\"error\":\"unknown op: " + MiniJson.Esc(op) + "\"}");
                    }
                }
                catch (Exception ex)
                {
                    WriteLine("{\"ok\":false,\"error\":\"" + MiniJson.Esc(ex.Message) + "\"}");
                }
            }
            return 0;
        }

        private static void WriteLine(string s)
        {
            Console.Out.WriteLine(s);
            Console.Out.Flush();
        }

        private static AutomationElement ResolveRoot(Dictionary<string, string> req, out long resolvedHwnd)
        {
            long hwndVal = MiniJson.GetLong(req, "hwnd", 0);
            IntPtr h = hwndVal != 0 ? new IntPtr(hwndVal) : GetForegroundWindow();
            resolvedHwnd = h.ToInt64();
            if (h != IntPtr.Zero)
            {
                try { return AutomationElement.FromHandle(h); }
                catch { }
            }
            resolvedHwnd = 0;
            return AutomationElement.RootElement;
        }

        private sealed class NodeInfo
        {
            public int Id;
            public int Depth;
            public string Name;
            public string AutoId;
            public string Type;
            public string ClassName;
            public int[] Bounds;
            public int Cx;
            public int Cy;
            public bool Enabled;
            public bool Focusable;
            public bool Offscreen;
            public string Value;
            public List<string> Patterns = new List<string>();
            public AutomationElement Element;
        }

        private static void HandleTree(Dictionary<string, string> req)
        {
            long hwnd;
            AutomationElement root = ResolveRoot(req, out hwnd);
            int maxNodes = (int)MiniJson.GetLong(req, "max_nodes", 150);
            int maxDepth = (int)MiniJson.GetLong(req, "max_depth", 12);
            bool includeOffscreen = MiniJson.GetBool(req, "include_offscreen", false);
            if (maxNodes < 1) maxNodes = 1;
            if (maxNodes > 500) maxNodes = 500;
            if (maxDepth < 1) maxDepth = 1;
            if (maxDepth > 25) maxDepth = 25;

            var nodes = new List<NodeInfo>();
            Collect(root, 0, maxDepth, maxNodes, includeOffscreen, nodes);

            var sb = new StringBuilder(4096);
            sb.Append("{\"ok\":true,\"hwnd\":").Append(hwnd).Append(",\"count\":").Append(nodes.Count).Append(",\"elements\":[");
            for (int i = 0; i < nodes.Count; i++)
            {
                if (i > 0) sb.Append(',');
                AppendNodeJson(sb, nodes[i]);
            }
            sb.Append("]}");
            WriteLine(sb.ToString());
        }

        private static void HandleFindOrInvoke(Dictionary<string, string> req, bool doInvoke)
        {
            long hwnd;
            AutomationElement root = ResolveRoot(req, out hwnd);
            string query = MiniJson.GetStr(req, "query");
            string autoIdFilter = MiniJson.GetStr(req, "auto_id");
            string typeFilter = MiniJson.GetStr(req, "control_type");
            bool exact = MiniJson.GetBool(req, "exact", false);
            int maxDepth = (int)MiniJson.GetLong(req, "max_depth", 14);
            if (maxDepth > 25) maxDepth = 25;

            var all = new List<NodeInfo>();
            Collect(root, 0, maxDepth, 600, false, all);

            NodeInfo best = null;
            int bestScore = int.MaxValue;
            string ql = (query ?? "").Trim().ToLowerInvariant();
            string al = (autoIdFilter ?? "").Trim().ToLowerInvariant();
            string tl = (typeFilter ?? "").Trim().ToLowerInvariant();

            foreach (var n in all)
            {
                if (!n.Enabled) continue;
                if (n.Offscreen) continue;
                if (n.Bounds[2] <= n.Bounds[0] || n.Bounds[3] <= n.Bounds[1]) continue;

                string nt = (n.Type ?? "").ToLowerInvariant();
                if (tl.Length > 0 && nt != tl) continue;

                string na = (n.AutoId ?? "").ToLowerInvariant();
                if (al.Length > 0 && na != al && (exact || !na.Contains(al))) continue;

                int rank = 0;
                if (ql.Length > 0)
                {
                    string nn = (n.Name ?? "").Trim().ToLowerInvariant();
                    string nv = (n.Value ?? "").Trim().ToLowerInvariant();
                    if (nn == ql || na == ql) rank = 0;
                    else if (!exact && nn.StartsWith(ql)) rank = 10;
                    else if (!exact && nn.Contains(ql)) rank = 20;
                    else if (!exact && na.Contains(ql)) rank = 30;
                    else if (!exact && nv.Contains(ql)) rank = 40;
                    else continue;
                }
                else if (al.Length == 0 && tl.Length == 0)
                {
                    continue;
                }

                int interactivePenalty = n.Patterns.Count > 0 ? 0 : 100;
                int areaPenalty = 0;
                long area = (long)(n.Bounds[2] - n.Bounds[0]) * (n.Bounds[3] - n.Bounds[1]);
                if (area > 400000) areaPenalty = 5;
                int score = rank + interactivePenalty + areaPenalty;
                if (score < bestScore)
                {
                    bestScore = score;
                    best = n;
                }
            }

            if (best == null)
            {
                WriteLine("{\"ok\":false,\"error\":\"no matching UI element found\"}");
                return;
            }

            bool invoked = false;
            string method = "";
            if (doInvoke && best.Element != null)
            {
                invoked = TryInvoke(best.Element, out method);
            }

            var sb = new StringBuilder(512);
            sb.Append("{\"ok\":true,\"hwnd\":").Append(hwnd)
              .Append(",\"invoked\":").Append(invoked ? "true" : "false")
              .Append(",\"method\":\"").Append(MiniJson.Esc(method))
              .Append("\",\"element\":");
            AppendNodeJson(sb, best);
            sb.Append('}');
            WriteLine(sb.ToString());
        }

        private static bool TryInvoke(AutomationElement el, out string method)
        {
            method = "";
            object pat;
            try
            {
                if (el.TryGetCurrentPattern(InvokePattern.Pattern, out pat))
                {
                    ((InvokePattern)pat).Invoke();
                    method = "invoke";
                    return true;
                }
            }
            catch { }
            try
            {
                if (el.TryGetCurrentPattern(TogglePattern.Pattern, out pat))
                {
                    ((TogglePattern)pat).Toggle();
                    method = "toggle";
                    return true;
                }
            }
            catch { }
            try
            {
                if (el.TryGetCurrentPattern(SelectionItemPattern.Pattern, out pat))
                {
                    ((SelectionItemPattern)pat).Select();
                    method = "select";
                    return true;
                }
            }
            catch { }
            try
            {
                if (el.TryGetCurrentPattern(ExpandCollapsePattern.Pattern, out pat))
                {
                    var ec = (ExpandCollapsePattern)pat;
                    if (ec.Current.ExpandCollapseState == ExpandCollapseState.Collapsed)
                        ec.Expand();
                    else
                        ec.Collapse();
                    method = "expand_collapse";
                    return true;
                }
            }
            catch { }
            return false;
        }

        private static void Collect(AutomationElement el, int depth, int maxDepth, int maxNodes, bool includeOffscreen, List<NodeInfo> outList)
        {
            if (el == null || outList.Count >= maxNodes || depth > maxDepth) return;

            bool keep = false;
            NodeInfo info = null;
            try
            {
                var cur = el.Current;
                bool off = cur.IsOffscreen;
                if (off && !includeOffscreen && depth > 0) return;

                Rect rect = cur.BoundingRectangle;
                bool validRect = !rect.IsEmpty && !double.IsInfinity(rect.Width) && !double.IsInfinity(rect.Height) && rect.Width > 0 && rect.Height > 0;
                string name = cur.Name ?? "";
                string autoId = cur.AutomationId ?? "";
                string ctype = cur.ControlType != null ? cur.ControlType.ProgrammaticName : "";
                if (ctype.StartsWith("ControlType.")) ctype = ctype.Substring("ControlType.".Length);

                var patterns = new List<string>(4);
                object pat;
                string val = "";
                try { if (el.TryGetCurrentPattern(InvokePattern.Pattern, out pat)) patterns.Add("invoke"); } catch { }
                try { if (el.TryGetCurrentPattern(TogglePattern.Pattern, out pat)) patterns.Add("toggle"); } catch { }
                try { if (el.TryGetCurrentPattern(SelectionItemPattern.Pattern, out pat)) patterns.Add("select"); } catch { }
                try { if (el.TryGetCurrentPattern(ExpandCollapsePattern.Pattern, out pat)) patterns.Add("expand"); } catch { }
                try
                {
                    if (el.TryGetCurrentPattern(ValuePattern.Pattern, out pat))
                    {
                        patterns.Add("value");
                        string v = ((ValuePattern)pat).Current.Value ?? "";
                        if (v.Length > 120) v = v.Substring(0, 120);
                        val = v;
                    }
                }
                catch { }

                bool isActionable = patterns.Count > 0 || cur.IsKeyboardFocusable ||
                    ctype == "Button" || ctype == "Edit" || ctype == "Hyperlink" ||
                    ctype == "MenuItem" || ctype == "TabItem" || ctype == "ListItem" ||
                    ctype == "TreeItem" || ctype == "CheckBox" || ctype == "RadioButton" ||
                    ctype == "ComboBox" || ctype == "Slider" || ctype == "Document";

                if (validRect && (isActionable || name.Trim().Length > 0 || autoId.Trim().Length > 0))
                {
                    bool skipContainer = (ctype == "Pane" || ctype == "Group" || ctype == "Custom" || ctype == "Window") &&
                                         patterns.Count == 0 && name.Trim().Length == 0 && autoId.Trim().Length == 0;
                    if (!skipContainer)
                    {
                        int l = (int)Math.Round(rect.Left);
                        int t = (int)Math.Round(rect.Top);
                        int r = (int)Math.Round(rect.Right);
                        int b = (int)Math.Round(rect.Bottom);
                        info = new NodeInfo
                        {
                            Id = outList.Count + 1,
                            Depth = depth,
                            Name = name.Length > 160 ? name.Substring(0, 160) : name,
                            AutoId = autoId,
                            Type = ctype,
                            ClassName = cur.ClassName ?? "",
                            Bounds = new[] { l, t, r, b },
                            Cx = (l + r) / 2,
                            Cy = (t + b) / 2,
                            Enabled = cur.IsEnabled,
                            Focusable = cur.IsKeyboardFocusable,
                            Offscreen = off,
                            Value = val,
                            Patterns = patterns,
                            Element = el
                        };
                        keep = true;
                    }
                }
            }
            catch
            {
                return;
            }

            if (keep && info != null)
            {
                outList.Add(info);
                if (outList.Count >= maxNodes) return;
            }

            if (depth >= maxDepth) return;
            try
            {
                var walker = TreeWalker.ControlViewWalker;
                AutomationElement child = walker.GetFirstChild(el);
                while (child != null && outList.Count < maxNodes)
                {
                    Collect(child, depth + 1, maxDepth, maxNodes, includeOffscreen, outList);
                    try { child = walker.GetNextSibling(child); }
                    catch { break; }
                }
            }
            catch { }
        }

        private static void AppendNodeJson(StringBuilder sb, NodeInfo n)
        {
            sb.Append("{\"id\":").Append(n.Id)
              .Append(",\"d\":").Append(n.Depth)
              .Append(",\"type\":\"").Append(MiniJson.Esc(n.Type))
              .Append("\",\"name\":\"").Append(MiniJson.Esc(n.Name))
              .Append("\",\"auto_id\":\"").Append(MiniJson.Esc(n.AutoId))
              .Append("\",\"bounds\":[").Append(n.Bounds[0]).Append(',').Append(n.Bounds[1]).Append(',').Append(n.Bounds[2]).Append(',').Append(n.Bounds[3])
              .Append("],\"cx\":").Append(n.Cx)
              .Append(",\"cy\":").Append(n.Cy)
              .Append(",\"enabled\":").Append(n.Enabled ? "true" : "false");
            if (n.Value.Length > 0)
                sb.Append(",\"value\":\"").Append(MiniJson.Esc(n.Value)).Append('"');
            if (n.Patterns.Count > 0)
            {
                sb.Append(",\"patterns\":[");
                for (int i = 0; i < n.Patterns.Count; i++)
                {
                    if (i > 0) sb.Append(',');
                    sb.Append('"').Append(MiniJson.Esc(n.Patterns[i])).Append('"');
                }
                sb.Append(']');
            }
            sb.Append('}');
        }
    }

    internal static class MiniJson
    {
        public static Dictionary<string, string> ParseObject(string s)
        {
            var dict = new Dictionary<string, string>(StringComparer.OrdinalIgnoreCase);
            int i = 0;
            SkipWs(s, ref i);
            if (i >= s.Length || s[i] != '{') return dict;
            i++;
            while (i < s.Length)
            {
                SkipWs(s, ref i);
                if (i >= s.Length || s[i] == '}') break;
                string key = ReadString(s, ref i);
                SkipWs(s, ref i);
                if (i < s.Length && s[i] == ':') i++;
                SkipWs(s, ref i);
                string val;
                if (i < s.Length && s[i] == '"')
                {
                    val = ReadString(s, ref i);
                }
                else
                {
                    int start = i;
                    while (i < s.Length && s[i] != ',' && s[i] != '}') i++;
                    val = s.Substring(start, i - start).Trim();
                }
                dict[key] = val;
                SkipWs(s, ref i);
                if (i < s.Length && s[i] == ',') i++;
            }
            return dict;
        }

        private static void SkipWs(string s, ref int i)
        {
            while (i < s.Length && char.IsWhiteSpace(s[i])) i++;
        }

        private static string ReadString(string s, ref int i)
        {
            if (i >= s.Length || s[i] != '"') return "";
            i++;
            var sb = new StringBuilder();
            while (i < s.Length)
            {
                char c = s[i++];
                if (c == '"') break;
                if (c == '\\' && i < s.Length)
                {
                    char e = s[i++];
                    switch (e)
                    {
                        case '"': sb.Append('"'); break;
                        case '\\': sb.Append('\\'); break;
                        case '/': sb.Append('/'); break;
                        case 'b': sb.Append('\b'); break;
                        case 'f': sb.Append('\f'); break;
                        case 'n': sb.Append('\n'); break;
                        case 'r': sb.Append('\r'); break;
                        case 't': sb.Append('\t'); break;
                        case 'u':
                            if (i + 4 <= s.Length)
                            {
                                int code;
                                if (int.TryParse(s.Substring(i, 4), System.Globalization.NumberStyles.HexNumber, null, out code))
                                    sb.Append((char)code);
                                i += 4;
                            }
                            break;
                        default: sb.Append(e); break;
                    }
                }
                else
                {
                    sb.Append(c);
                }
            }
            return sb.ToString();
        }

        public static string GetStr(Dictionary<string, string> d, string k)
        {
            string v;
            return d.TryGetValue(k, out v) ? v : "";
        }

        public static long GetLong(Dictionary<string, string> d, string k, long def)
        {
            string v;
            long r;
            if (d.TryGetValue(k, out v) && long.TryParse(v, out r)) return r;
            return def;
        }

        public static bool GetBool(Dictionary<string, string> d, string k, bool def)
        {
            string v;
            if (!d.TryGetValue(k, out v)) return def;
            if (string.Equals(v, "true", StringComparison.OrdinalIgnoreCase) || v == "1") return true;
            if (string.Equals(v, "false", StringComparison.OrdinalIgnoreCase) || v == "0") return false;
            return def;
        }

        public static string Esc(string s)
        {
            if (string.IsNullOrEmpty(s)) return "";
            var sb = new StringBuilder(s.Length + 8);
            foreach (char c in s)
            {
                switch (c)
                {
                    case '"': sb.Append("\\\""); break;
                    case '\\': sb.Append("\\\\"); break;
                    case '\b': sb.Append("\\b"); break;
                    case '\f': sb.Append("\\f"); break;
                    case '\n': sb.Append("\\n"); break;
                    case '\r': sb.Append("\\r"); break;
                    case '\t': sb.Append("\\t"); break;
                    default:
                        if (c < 0x20) sb.AppendFormat("\\u{0:x4}", (int)c);
                        else sb.Append(c);
                        break;
                }
            }
            return sb.ToString();
        }
    }
}
