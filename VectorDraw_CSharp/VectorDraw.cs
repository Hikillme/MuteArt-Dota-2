// VectorDraw — рисует введённый текст векторно (по контурам) мышью на найденном на экране холсте.
// Сборка: build.bat (компилятор csc из .NET Framework 4, есть в любой Windows 10/11).
using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.Drawing.Drawing2D;
using System.Drawing.Imaging;
using System.Globalization;
using System.IO;
using System.Runtime.InteropServices;
using System.Text;
using System.Threading;
using System.Threading.Tasks;
using System.Windows.Forms;

namespace VectorDraw
{
    static class Program
    {
        [STAThread]
        static void Main()
        {
            try { Native.SetProcessDPIAware(); } catch { }
            Application.EnableVisualStyles();
            Application.SetCompatibleTextRenderingDefault(false);
            Application.Run(new MainForm());
        }
    }

    // ------------------------------------------------------------------ WinAPI
    [StructLayout(LayoutKind.Sequential)]
    struct MOUSEINPUT { public int dx, dy; public uint mouseData, dwFlags, time; public IntPtr dwExtraInfo; }
    [StructLayout(LayoutKind.Sequential)]
    struct KEYBDINPUT { public ushort wVk, wScan; public uint dwFlags, time; public IntPtr dwExtraInfo; }
    [StructLayout(LayoutKind.Explicit)]
    struct InputUnion { [FieldOffset(0)] public MOUSEINPUT mi; [FieldOffset(0)] public KEYBDINPUT ki; }
    [StructLayout(LayoutKind.Sequential)]
    struct INPUT { public uint type; public InputUnion u; }
    [StructLayout(LayoutKind.Sequential)]
    struct POINT { public int x, y; }
    [StructLayout(LayoutKind.Sequential)]
    struct MSG { public IntPtr hwnd; public uint message; public IntPtr wParam, lParam; public uint time; public POINT pt; }
    [StructLayout(LayoutKind.Sequential)]
    struct MSLLHOOKSTRUCT { public POINT pt; public uint mouseData, flags, time; public IntPtr extra; }
    [StructLayout(LayoutKind.Sequential)]
    struct KBDLLHOOKSTRUCT { public uint vkCode, scanCode, flags, time; public IntPtr extra; }

    static class Native
    {
        public delegate IntPtr HookProc(int code, IntPtr w, IntPtr l);

        [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
        [DllImport("user32.dll", SetLastError = true)] public static extern uint SendInput(uint n, INPUT[] inputs, int size);
        [DllImport("user32.dll")] public static extern bool SetCursorPos(int x, int y);
        [DllImport("user32.dll", SetLastError = true)] public static extern IntPtr SetWindowsHookEx(int id, HookProc proc, IntPtr hMod, uint tid);
        [DllImport("user32.dll")] public static extern bool UnhookWindowsHookEx(IntPtr h);
        [DllImport("user32.dll")] public static extern IntPtr CallNextHookEx(IntPtr h, int code, IntPtr w, IntPtr l);
        [DllImport("kernel32.dll")] public static extern IntPtr GetModuleHandle(string name);
        [DllImport("kernel32.dll")] public static extern uint GetCurrentThreadId();
        [DllImport("user32.dll")] public static extern int GetMessage(out MSG m, IntPtr h, uint a, uint b);
        [DllImport("user32.dll")] public static extern bool PeekMessage(out MSG m, IntPtr h, uint a, uint b, uint remove);
        [DllImport("user32.dll")] public static extern bool PostThreadMessage(uint tid, uint msg, IntPtr w, IntPtr l);
        [DllImport("user32.dll")] public static extern bool RegisterHotKey(IntPtr h, int id, uint mod, uint vk);
        [DllImport("user32.dll")] public static extern bool UnregisterHotKey(IntPtr h, int id);
        [DllImport("user32.dll")] public static extern uint MapVirtualKey(uint code, uint type);
        [DllImport("winmm.dll")] public static extern uint timeBeginPeriod(uint p);
        [DllImport("winmm.dll")] public static extern uint timeEndPeriod(uint p);
        [DllImport("gdi32.dll", CharSet = CharSet.Unicode)] public static extern IntPtr CreateDC(string driver, string device, string output, IntPtr init);
        [DllImport("gdi32.dll")] public static extern bool DeleteDC(IntPtr hdc);
        [DllImport("gdi32.dll")] public static extern int GetDeviceCaps(IntPtr hdc, int index);

        // Частота обновления монитора, на котором находится точка (без доступа к игре).
        public static int MonitorHz(Point p)
        {
            try
            {
                Screen sc = Screen.FromPoint(p);
                IntPtr dc = CreateDC(sc.DeviceName, null, null, IntPtr.Zero);
                if (dc == IntPtr.Zero) return 60;
                int hz = GetDeviceCaps(dc, 116 /*VREFRESH*/);
                DeleteDC(dc);
                return hz > 1 ? hz : 60;
            }
            catch { return 60; }
        }
    }

    // ------------------------------------------------------------------ Мышь / клавиатура
    class MouseDriver
    {
        public bool UseSetCursorPos;
        public bool RightButton; // рисовать правой кнопкой мыши
        readonly Rectangle vs = SystemInformation.VirtualScreen;
        int lastX = int.MinValue, lastY = int.MinValue;
        static readonly int InputSize = Marshal.SizeOf(typeof(INPUT));

        // Если задан — события не отправляются в систему, а передаются сюда (для тестов): x, y, кнопка нажата.
        public static Action<int, int, bool> Trace;
        public static Action<ushort, bool> KeyTrace;
        bool traceDown;

        void SendMouse(int dx, int dy, uint flags)
        {
            if (Trace != null)
            {
                if ((flags & 0x000A) != 0) traceDown = true;  // LEFTDOWN | RIGHTDOWN
                if ((flags & 0x0014) != 0) traceDown = false; // LEFTUP | RIGHTUP
                Trace(lastX, lastY, traceDown);
                return;
            }
            INPUT[] a = new INPUT[1];
            a[0].type = 0;
            a[0].u.mi.dx = dx;
            a[0].u.mi.dy = dy;
            a[0].u.mi.dwFlags = flags;
            Native.SendInput(1, a, InputSize);
        }

        public void Move(double x, double y, bool force)
        {
            int ix = (int)Math.Round(x), iy = (int)Math.Round(y);
            if (!force && ix == lastX && iy == lastY) return;
            lastX = ix; lastY = iy;
            if (UseSetCursorPos && Trace == null) { Native.SetCursorPos(ix, iy); return; }
            int nx = (int)((ix - vs.Left + 0.5) * 65536.0 / vs.Width);
            int ny = (int)((iy - vs.Top + 0.5) * 65536.0 / vs.Height);
            SendMouse(nx, ny, 0x0001 | 0x8000 | 0x4000); // MOVE | ABSOLUTE | VIRTUALDESK
        }

        public void Down() { SendMouse(0, 0, RightButton ? 0x0008u : 0x0002u); }
        public void Up() { SendMouse(0, 0, RightButton ? 0x0010u : 0x0004u); }

        public void Key(ushort vk, bool up)
        {
            if (Trace != null) { if (KeyTrace != null) KeyTrace(vk, up); return; }
            INPUT[] a = new INPUT[1];
            a[0].type = 1;
            a[0].u.ki.wVk = vk;
            a[0].u.ki.wScan = (ushort)Native.MapVirtualKey(vk, 0);
            uint f = 0x0008; // KEYEVENTF_SCANCODE — игры читают скан-коды
            if (up) f |= 0x0002;
            if (vk == 0xA3 || vk == 0xA5) f |= 0x0001; // правые Ctrl/Alt — extended
            a[0].u.ki.dwFlags = f;
            Native.SendInput(1, a, InputSize);
        }
    }

    // Глобальные хуки: блокировка физической мыши пользователя + Esc для остановки.
    class InputGuard
    {
        Thread th;
        uint tid;
        IntPtr hMouse, hKey;
        Native.HookProc mouseProc, keyProc;
        readonly ManualResetEvent ready = new ManualResetEvent(false);
        public volatile bool BlockMouse;
        public Action OnEsc;

        public void Start()
        {
            th = new Thread(Run);
            th.IsBackground = true;
            th.Start();
            ready.WaitOne(3000);
        }

        public void Stop()
        {
            BlockMouse = false;
            if (th == null) return;
            Native.PostThreadMessage(tid, 0x0012 /*WM_QUIT*/, IntPtr.Zero, IntPtr.Zero);
            th.Join(2000);
            th = null;
        }

        void Run()
        {
            MSG m;
            Native.PeekMessage(out m, IntPtr.Zero, 0, 0, 0); // создать очередь сообщений
            tid = Native.GetCurrentThreadId();
            mouseProc = MouseHook;
            keyProc = KeyHook;
            IntPtr mod = Native.GetModuleHandle(null);
            hMouse = Native.SetWindowsHookEx(14 /*WH_MOUSE_LL*/, mouseProc, mod, 0);
            hKey = Native.SetWindowsHookEx(13 /*WH_KEYBOARD_LL*/, keyProc, mod, 0);
            ready.Set();
            while (Native.GetMessage(out m, IntPtr.Zero, 0, 0) > 0) { }
            if (hMouse != IntPtr.Zero) Native.UnhookWindowsHookEx(hMouse);
            if (hKey != IntPtr.Zero) Native.UnhookWindowsHookEx(hKey);
        }

        IntPtr MouseHook(int code, IntPtr w, IntPtr l)
        {
            if (code >= 0 && BlockMouse)
            {
                MSLLHOOKSTRUCT s = (MSLLHOOKSTRUCT)Marshal.PtrToStructure(l, typeof(MSLLHOOKSTRUCT));
                if ((s.flags & 0x3) == 0) return (IntPtr)1; // не инъецировано => от пользователя => глотаем
            }
            return Native.CallNextHookEx(hMouse, code, w, l);
        }

        IntPtr KeyHook(int code, IntPtr w, IntPtr l)
        {
            if (code >= 0)
            {
                int msg = w.ToInt32();
                KBDLLHOOKSTRUCT s = (KBDLLHOOKSTRUCT)Marshal.PtrToStructure(l, typeof(KBDLLHOOKSTRUCT));
                if (s.vkCode == 0x1B && (s.flags & 0x10) == 0) // Esc, не инъецирован
                {
                    if ((msg == 0x100 || msg == 0x104) && OnEsc != null) OnEsc();
                    return (IntPtr)1;
                }
            }
            return Native.CallNextHookEx(hKey, code, w, l);
        }
    }

    // ------------------------------------------------------------------ Рисование
    class DrawSettings
    {
        public double Speed;
        public bool Instant;
        public int PauseMs, PressMs, CornerMs;
        public int KeyMs;       // пауза после нажатия/перед отпусканием клавиши-модификатора
        public int KeyRelease;  // 0 = после буквы, 1 = после штриха, 2 = в конце текста
        public double TickHz;      // > 0 — режим тикрейта: скорость по отрезкам (прямые быстро, дуги по кривизне)
        public double TickMaxStep; // макс. шаг за тик, px (на прямых)
        public double TickTol;     // допустимое отклонение хорды от дуги, px
        public bool TickAdaptive;  // ускорение на прямых (выключено: на больших текстах игра теряла линии)
        public bool VertexMode;    // «по вершинам»: курсор стоит на каждой вершине ~1.3 тика, между вершинами — сразу
        public double VertexHoldMs;
        public double VertexEps;   // упрощение ломаной (Рамер — Дуглас — Пекер), px
        public ushort ModVk;
        public bool UseSetCursorPos;
        public bool RightButton;
    }

    class Drawer
    {
        public volatile bool Abort;

        public bool Run(List<Stroke> strokes, DrawSettings s, Action<int, int> progress)
        {
            MouseDriver md = new MouseDriver();
            md.UseSetCursorPos = s.UseSetCursorPos;
            md.RightButton = s.RightButton;
            bool down = false, modDown = false;
            Native.timeBeginPeriod(1);
            try
            {
                for (int i = 0; i < strokes.Count; i++)
                {
                    if (Abort) return false;
                    if (progress != null) progress(i + 1, strokes.Count);
                    List<PointF> p = strokes[i].Pts;
                    if (p.Count < 2) continue;

                    md.Move(p[0].X, p[0].Y, true);
                    Wait(Math.Max(1, s.PressMs));
                    if (s.ModVk != 0 && !modDown) { md.Key(s.ModVk, false); modDown = true; Wait(s.KeyMs); }
                    md.Down(); down = true;
                    Wait(s.PressMs);

                    if (s.VertexMode && strokes[i].DurationSec <= 0) VertexWalk(md, p, s);
                    else Walk(md, p, StrokeSpeed(strokes[i], s), s);

                    Wait(s.PressMs);
                    md.Up(); down = false;
                    if (modDown && ReleaseAfter(strokes, i, s.KeyRelease))
                    {
                        Wait(s.KeyMs);
                        md.Key(s.ModVk, true); modDown = false;
                    }
                    Wait(s.PauseMs);
                }
                return !Abort;
            }
            finally
            {
                if (down) md.Up();
                if (modDown) md.Key(s.ModVk, true);
                Native.timeEndPeriod(1);
            }
        }

        // Режим «по вершинам». Игра берёт позицию курсора раз в тик (≈30/с) и соединяет точки прямыми,
        // поэтому важно только, где курсор стоит в момент тика. Курсор ставится на каждую вершину
        // упрощённой ломаной и держится там дольше тика — каждая вершина попадёт хотя бы в один снимок.
        void VertexWalk(MouseDriver md, List<PointF> p, DrawSettings s)
        {
            List<PointF> v = Simplify(p, s.VertexEps);
            for (int k = 1; k < v.Count && !Abort; k++)
            {
                md.Move(v[k].X, v[k].Y, true);
                Wait((int)Math.Ceiling(s.VertexHoldMs));
            }
        }

        // Упрощение ломаной (Рамер — Дуглас — Пекер): убирает точки, лежащие ближе eps к прямой.
        public static List<PointF> Simplify(List<PointF> p, double eps)
        {
            int n = p.Count;
            if (n <= 2 || eps <= 0) return new List<PointF>(p);
            bool[] keep = new bool[n];
            keep[0] = keep[n - 1] = true;
            Stack<int[]> st = new Stack<int[]>();
            st.Push(new int[] { 0, n - 1 });
            while (st.Count > 0)
            {
                int[] r = st.Pop();
                int a = r[0], b = r[1];
                double best = -1; int bi = -1;
                for (int i = a + 1; i < b; i++)
                {
                    double d = SegDist(p[i], p[a], p[b]);
                    if (d > best) { best = d; bi = i; }
                }
                if (bi >= 0 && best > eps) { keep[bi] = true; st.Push(new int[] { a, bi }); st.Push(new int[] { bi, b }); }
            }
            List<PointF> res = new List<PointF>();
            for (int i = 0; i < n; i++) if (keep[i]) res.Add(p[i]);
            return res;
        }

        static double SegDist(PointF q, PointF a, PointF b)
        {
            double dx = b.X - a.X, dy = b.Y - a.Y, l2 = dx * dx + dy * dy;
            double t = l2 < 1e-12 ? 0 : ((q.X - a.X) * dx + (q.Y - a.Y) * dy) / l2;
            t = Math.Max(0, Math.Min(1, t));
            double x = a.X + dx * t - q.X, y = a.Y + dy * t - q.Y;
            return Math.Sqrt(x * x + y * y);
        }

        // Отпускать ли клавишу после штриха i.
        static bool ReleaseAfter(List<Stroke> strokes, int i, int mode)
        {
            if (i >= strokes.Count - 1) return true;
            if (mode == 2) return false;
            if (mode == 1) return true;
            int g = strokes[i].Group;
            return g < 0 || strokes[i + 1].Group != g;
        }

        void Wait(int ms)
        {
            if (ms <= 0) return;
            Stopwatch sw = Stopwatch.StartNew();
            while (!Abort && sw.ElapsedMilliseconds < ms) Thread.Sleep(Math.Min(10, Math.Max(1, ms - (int)sw.ElapsedMilliseconds)));
        }

        // Острый угол: направление меняется больше чем на 25°. На дугах (мелкие повороты) не останавливаемся.
        public static bool IsCorner(PointF a, PointF b, PointF c)
        {
            double ux = b.X - a.X, uy = b.Y - a.Y, vx = c.X - b.X, vy = c.Y - b.Y;
            double lu = Math.Sqrt(ux * ux + uy * uy), lv = Math.Sqrt(vx * vx + vy * vy);
            if (lu < 1e-6 || lv < 1e-6) return false;
            return (ux * vx + uy * vy) / (lu * lv) < 0.906; // cos 25°
        }

        public static int CountCorners(List<PointF> p)
        {
            int n = 0;
            for (int k = 1; k + 1 < p.Count; k++) if (IsCorner(p[k - 1], p[k], p[k + 1])) n++;
            return n;
        }

        // Штрих делится на участки по острым углам; на углу курсор стоит cornerMs,
        // чтобы игра (опрашивающая мышь раз в тик) не срезала угол.
        void Walk(MouseDriver md, List<PointF> p, double speed, DrawSettings s)
        {
            int start = 0;
            for (int k = 1; k < p.Count; k++)
            {
                bool last = k == p.Count - 1;
                if (!last && !IsCorner(p[k - 1], p[k], p[k + 1])) continue;
                WalkRun(md, p, start, k, SegSpeeds(p, start, k, speed, s));
                if (Abort) return;
                if (!last) Wait(s.CornerMs);
                start = k;
            }
        }

        public const double MaxStep = 2.0;     // макс. сдвиг курсора за одно событие, px
        public const double FastSpeed = 5000;  // скорость режима «очень быстро», px/с

        static double TurnAngle(PointF a, PointF b, PointF c)
        {
            double ux = b.X - a.X, uy = b.Y - a.Y, vx = c.X - b.X, vy = c.Y - b.Y;
            double lu = Math.Sqrt(ux * ux + uy * uy), lv = Math.Sqrt(vx * vx + vy * vy);
            if (lu < 1e-9 || lv < 1e-9) return 0;
            double c0 = (ux * vx + uy * vy) / (lu * lv);
            return Math.Acos(Math.Max(-1.0, Math.Min(1.0, c0)));
        }

        // Скорость на каждом отрезке участка p[i0..i1].
        // Режим тикрейта: игра берёт одну точку за тик и соединяет точки прямыми. На прямой это не
        // портит линию — идём с максимальным шагом за тик; на дуге радиуса r хорда длины L отходит
        // от дуги на L²/(8r), поэтому шаг за тик = √(8·r·допуск).
        public static double[] SegSpeeds(List<PointF> p, int i0, int i1, double speed, DrawSettings s)
        {
            int n = i1 - i0;
            double[] v = new double[Math.Max(0, n)];
            for (int k = 0; k < n; k++)
            {
                if (s.TickHz <= 0 || !s.TickAdaptive) { v[k] = speed; continue; }
                int g = i0 + k;
                double dx = p[g + 1].X - p[g].X, dy = p[g + 1].Y - p[g].Y;
                double len = Math.Sqrt(dx * dx + dy * dy);
                double th = 0;
                if (g > i0) th = Math.Max(th, TurnAngle(p[g - 1], p[g], p[g + 1]));
                if (g + 1 < i1) th = Math.Max(th, TurnAngle(p[g], p[g + 1], p[g + 2]));
                double step = s.TickMaxStep;
                if (th > 1e-4)
                {
                    double r = len / th;
                    step = Math.Sqrt(8 * r * Math.Max(0.1, s.TickTol));
                }
                step = Math.Max(MaxStep, Math.Min(s.TickMaxStep, step));
                v[k] = step * s.TickHz;
            }
            return v;
        }

        public static double PathLength(List<PointF> p)
        {
            double l = 0;
            for (int i = 1; i < p.Count; i++)
            {
                double dx = p[i].X - p[i - 1].X, dy = p[i].Y - p[i - 1].Y;
                l += Math.Sqrt(dx * dx + dy * dy);
            }
            return l;
        }

        // Скорость штриха: у теста частоты — длина / заданное время, иначе из настроек.
        static double StrokeSpeed(Stroke st, DrawSettings s)
        {
            if (st.DurationSec > 0) return Math.Max(1.0, PathLength(st.Pts) / st.DurationSec);
            return s.Instant || s.Speed <= 0 ? FastSpeed : s.Speed;
        }

        // Оценка длительности рисования (для подсказки под превью).
        public static double EstimateSeconds(List<Stroke> strokes, DrawSettings s)
        {
            double sec = 0;
            foreach (Stroke st in strokes)
            {
                if (s.VertexMode && st.DurationSec <= 0)
                {
                    sec += (3.0 * s.PressMs + s.PauseMs + 2) / 1000.0;
                    sec += (Simplify(st.Pts, s.VertexEps).Count - 1) * Math.Ceiling(s.VertexHoldMs) / 1000.0;
                    continue;
                }
                double speed = StrokeSpeed(st, s);
                List<PointF> p = st.Pts;
                sec += (3.0 * s.PressMs + s.PauseMs + 2) / 1000.0;
                int start = 0;
                for (int k = 1; k < p.Count; k++)
                {
                    bool last = k == p.Count - 1;
                    if (!last && !IsCorner(p[k - 1], p[k], p[k + 1])) continue;
                    double[] v = SegSpeeds(p, start, k, speed, s);
                    for (int j = 0; j < v.Length; j++)
                    {
                        double dx = p[start + j + 1].X - p[start + j].X, dy = p[start + j + 1].Y - p[start + j].Y;
                        sec += Math.Sqrt(dx * dx + dy * dy) / v[j];
                    }
                    if (!last) sec += s.CornerMs / 1000.0;
                    start = k;
                }
            }
            if (s.ModVk != 0) sec += 2.0 * s.KeyMs / 1000.0;
            return sec;
        }

        // Ведёт курсор вдоль ломаной p[i0..i1] со скоростью v[k] на k-м отрезке; события
        // отправляются с шагом не больше MaxStep px и через каждую вершину — без «телепортов».
        void WalkRun(MouseDriver md, List<PointF> p, int i0, int i1, double[] v)
        {
            int n = i1 - i0 + 1;
            double[] cum = new double[n];
            double[] tim = new double[n];
            for (int k = 1; k < n; k++)
            {
                double dx = p[i0 + k].X - p[i0 + k - 1].X, dy = p[i0 + k].Y - p[i0 + k - 1].Y;
                double len = Math.Sqrt(dx * dx + dy * dy);
                cum[k] = cum[k - 1] + len;
                tim[k] = tim[k - 1] + len / Math.Max(1.0, v[k - 1]);
            }
            double total = cum[n - 1], totalT = tim[n - 1];
            Stopwatch sw = Stopwatch.StartNew();
            int seg = 0, tseg = 0;
            double sent = 0;
            while (!Abort)
            {
                double t = sw.Elapsed.TotalSeconds;
                double d;
                if (t >= totalT) d = total;
                else
                {
                    while (tseg < n - 2 && tim[tseg + 1] <= t) tseg++;
                    d = Math.Min(cum[tseg + 1], cum[tseg] + (t - tim[tseg]) * v[tseg]);
                }
                while (sent < d - 1e-9)
                {
                    double next = Math.Min(d, sent + MaxStep);
                    if (next >= cum[seg + 1]) next = cum[seg + 1]; // не перепрыгивать вершину
                    double len = cum[seg + 1] - cum[seg];
                    double f = len > 1e-9 ? (next - cum[seg]) / len : 1.0;
                    PointF a = p[i0 + seg], b = p[i0 + seg + 1];
                    md.Move(a.X + (b.X - a.X) * f, a.Y + (b.Y - a.Y) * f, false);
                    sent = next;
                    if (sent >= cum[seg + 1] && seg < n - 2) seg++;
                }
                if (d >= total) break;
                Thread.Sleep(1);
            }
            if (!Abort) md.Move(p[i1].X, p[i1].Y, false);
        }
    }

    // ------------------------------------------------------------------ Текст -> векторные штрихи
    class Stroke
    {
        public List<PointF> Pts = new List<PointF>();
        public bool Closed;
        public int Group = -1; // номер буквы (для удержания клавиши на всю букву); -1 = сам по себе
        public double DurationSec; // > 0 — провести штрих ровно за это время (тест частоты), без остановок
    }

    // Встроенный однолинейный шрифт: каждая буква — несколько простых ломаных.
    // Сетка: x 0..4, y 0 (верх) .. 8 (базовая линия). Штрихи через '|', точки через пробел.
    static class StrokeFont
    {
        const float Advance = 6f, SpaceAdvance = 5f, LineHeight = 13f;
        static readonly Dictionary<char, string> G = new Dictionary<char, string>();
        public static Dictionary<char, string> Default { get { return G; } }

        static void D(string chars, string def) { foreach (char c in chars) G[c] = def; }

        static StrokeFont()
        {
            // Дуга: aCX,CY,RX,RY,A0,A1 — эллипс с центром (CX,CY), углы в градусах,
            // 0 = вправо, 90 = вниз, 270 = вверх (ось Y направлена вниз). Идём от A0 к A1.
            const string O = "a2,4,2,4,-90,270";
            const string C = "a2,4,2,4,315,45";
            const string P = "0,8 0,0 2,0 a2,2,2,2,-90,90 0,4";
            const string B = "0,8 0,0 2.3,0 a2.3,2,1.6,2,-90,90 0,4|0,4 a2.2,6,1.8,2,-90,90 0,8";
            const string Three = "a2,2,1.8,2,200,450 a2,6,2,2,-90,150";
            const string Soft = "0,0 0,8 a2,6,2,2,90,-90 0,4"; // Ь
            const string I = "0,0 0,8 4,0 4,8";
            const string Sh = "0,0 0,8 4,8 4,0|2,0 2,8";
            const string Tail = "|4,8 4.6,8 4.6,9.5";
            // Латиница (+ совпадающие по виду кириллические)
            D("AА", "0,8 2,0 4,8|1,5 3,5");
            D("BВ", B);
            D("CС", C);
            D("D", "0,0 0,8 a1,4,3,4,90,-90 0,0");
            D("EЕ", "4,0 0,0 0,8 4,8|0,4 3,4");
            D("F", "4,0 0,0 0,8|0,4 3,4");
            D("G", "a2,4,2,4,325,35 4,4.8 2.2,4.8");
            D("HН", "0,0 0,8|4,0 4,8|0,4 4,4");
            D("I", "1,0 3,0|2,0 2,8|1,8 3,8");
            D("J", "4,0 4,6 a2,6,2,2,0,165");
            D("KК", "0,0 0,8|4,0 0,5|1,4 4,8");
            D("L", "0,0 0,8 4,8");
            D("MМ", "0,8 0,0 2,4 4,0 4,8");
            D("N", "0,8 0,0 4,8 4,0");
            D("OО", O);
            D("PР", P);
            D("Q", O + "|2.6,6 4,8.5");
            D("R", P + "|2,4 4,8");
            D("S", "a2,2,2,2,340,90 a2,6,2,2,-90,160");
            D("TТ", "0,0 4,0|2,0 2,8");
            D("U", "0,0 0,6 a2,6,2,2,180,0 4,0");
            D("V", "0,0 2,8 4,0");
            D("W", "0,0 1,8 2,4 3,8 4,0");
            D("XХ", "0,0 4,8|4,0 0,8");
            D("Y", "0,0 2,4 4,0|2,4 2,8");
            D("Z", "0,0 4,0 0,8 4,8");
            // Кириллица
            D("Б", "4,0 0,0 " + Soft.Substring(4));
            D("Г", "4,0 0,0 0,8");
            D("Д", "0,9.5 0,8 4,8 4,9.5|0.5,8 1.5,0 3.5,0 3.5,8");
            D("Ё", "4,0 0,0 0,8 4,8|0,4 3,4|1,-1.6 1,-1|3,-1.6 3,-1");
            D("Ж", "2,0 2,8|0,0 2,4 4,0|0,8 2,4 4,8");
            D("З", Three);
            D("И", I);
            D("Й", I + "|a2,-2.2,1,1,150,30");
            D("Л", "0,8 1,0 4,0 4,8");
            D("П", "0,8 0,0 4,0 4,8");
            D("У", "0,0 2,5|4,0 1,8");
            D("Ф", "2,0 2,8|a2,3,2,2,-90,270");
            D("Ц", "0,0 0,8 4,8 4,0" + Tail);
            D("Ч", "0,0 0,2 a2,2,2,2,180,90 4,4|4,0 4,8");
            D("Ш", Sh);
            D("Щ", Sh + Tail);
            D("Ъ", "0,0 1,0 1,8 a2.5,6,1.5,2,90,-90 1,4");
            D("Ы", "0,0 0,8 a1.2,6,1.3,2,90,-90 0,4|4,0 4,8");
            D("Ь", Soft);
            D("Э", "a2,4,2,4,225,495|1,4 4,4");
            D("Ю", "0,0 0,8|0,4 1.4,4|a2.7,4,1.3,4,-90,270");
            D("Я", "4,8 4,0 2,0 a2,2,2,2,-90,-270 4,4|1.6,4 0,8");
            // Цифры
            D("0", O + "|3.4,1.2 0.6,6.8");
            D("1", "1,2 2,0 2,8|1,8 3,8");
            D("2", "a2,2,2,2,200,380 0,8 4,8");
            D("3", Three);
            D("4", "3,8 3,0 0,6 4,6");
            D("5", "4,0 0.3,0 0,4 a2,5.8,2,2.2,-120,150");
            D("6", "a2,4,2,4,290,180 a2,5.8,2,2.2,180,540");
            D("7", "0,0 4,0 1,8");
            D("8", "a2,2,1.7,2,90,450 a2,6,2,2,-90,270");
            D("9", "a2,2.2,2,2.2,0,360 a2,4,2,4,0,110");
            // Знаки
            D(".", "2,7.5 2,8");
            D(",", "2,7 2,8 1,9");
            D("!", "2,0 2,5.5|2,7.5 2,8");
            D("?", "a2,2,2,2,200,400 2,4.3 2,5.5|2,7.5 2,8");
            D("-", "1,4 3,4");
            D("+", "0,4 4,4|2,2 2,6");
            D("=", "0,3 4,3|0,5 4,5");
            D(":", "2,2.5 2,3|2,7.5 2,8");
            D(";", "2,2.5 2,3|2,7 2,8 1,9");
            D("/", "0,8 4,0");
            D("\\", "0,0 4,8");
            D("(", "a4,4,2.5,4.5,240,120");
            D(")", "a0,4,2.5,4.5,-60,60");
            D("'", "2,0 2,2");
            D("\"", "1,0 1,2|3,0 3,2");
            D("*", "2,2 2,6|0.5,3 3.5,5|3.5,3 0.5,5");
            D("_", "0,8 4,8");
            D("<", "4,1 0,4 4,7");
            D(">", "0,1 4,4 0,7");
            D("#", "1,1 1,7|3,1 3,7|0,3 4,3|0,5 4,5");
            D("%", "0,8 4,0|a0.8,1,0.7,1,0,360|a3.2,7,0.7,1,0,360");
            D("@", "a2,4,0.9,1.3,0,360|2.9,2.7 2.9,5.4 a2,4,2,4,20,-290");
        }

        static float Num(string s) { return float.Parse(s, CultureInfo.InvariantCulture); }

        static void AddPt(List<PointF> pl, float x, float y)
        {
            if (pl.Count > 0)
            {
                PointF l = pl[pl.Count - 1];
                if (Math.Abs(l.X - x) < 1e-4f && Math.Abs(l.Y - y) < 1e-4f) return;
            }
            pl.Add(new PointF(x, y));
        }

        // flat — допустимое отклонение ломаной от дуги, в единицах сетки.
        static List<List<PointF>> Parse(string def, float ox, float oy, float flat)
        {
            List<List<PointF>> res = new List<List<PointF>>();
            foreach (string part in def.Split('|'))
            {
                List<PointF> pl = new List<PointF>();
                foreach (string tok in part.Split(new char[] { ' ' }, StringSplitOptions.RemoveEmptyEntries))
                {
                    if (tok[0] == 'a')
                    {
                        string[] v = tok.Substring(1).Split(',');
                        float cx = Num(v[0]), cy = Num(v[1]), rx = Num(v[2]), ry = Num(v[3]);
                        double a0 = Num(v[4]) * Math.PI / 180.0, a1 = Num(v[5]) * Math.PI / 180.0;
                        double span = a1 - a0;
                        double r = Math.Max(rx, ry);
                        double step = 2 * Math.Acos(Math.Max(-1.0, 1.0 - flat / r));
                        if (double.IsNaN(step) || step < 1e-3) step = 1e-3;
                        int n = (int)Math.Ceiling(Math.Abs(span) / step);
                        n = Math.Max(n, (int)Math.Ceiling(Math.Abs(span) / (Math.PI / 4))); // не грубее восьмиугольника
                        n = Math.Max(1, Math.Min(n, 4000));
                        for (int i = 0; i <= n; i++)
                        {
                            double a = a0 + span * i / n;
                            AddPt(pl, ox + cx + rx * (float)Math.Cos(a), oy + cy + ry * (float)Math.Sin(a));
                        }
                    }
                    else
                    {
                        string[] xy = tok.Split(',');
                        AddPt(pl, ox + Num(xy[0]), oy + Num(xy[1]));
                    }
                }
                if (pl.Count >= 2) res.Add(pl);
            }
            return res;
        }

        // Тестовый «шрифт» из одних прямых, задан вручную (для проверки без настоящего шрифта).
        public static readonly Dictionary<char, string> TestFont = MakeTestFont();

        static Dictionary<char, string> MakeTestFont()
        {
            Dictionary<char, string> f = new Dictionary<char, string>();
            f['H'] = "0,0 0,8|4,0 4,8|0,4 4,4";
            f['E'] = "4,0 0,0 0,8 4,8|0,4 3,4";
            f['L'] = "0,0 0,8 4,8";
            f['O'] = "0,0 4,0 4,8 0,8 0,0";
            f['W'] = "0,0 1,8 2,4 3,8 4,0";
            f['R'] = "0,8 0,0 4,0 4,4 0,4|1.5,4 4,8";
            f['D'] = "0,0 3,0 4,1.5 4,6.5 3,8 0,8 0,0";
            // Остальной алфавит — тоже только прямые (для теста длинного текста)
            f['A'] = "0,8 2,0 4,8|1,5 3,5";
            f['B'] = "0,0 0,8 3,8 4,7 4,5 3,4 0,4|0,0 3,0 4,1 4,3 3,4";
            f['C'] = "4,0 0,0 0,8 4,8";
            f['F'] = "4,0 0,0 0,8|0,4 3,4";
            f['G'] = "4,0 0,0 0,8 4,8 4,4 2,4";
            f['I'] = "1,0 3,0|2,0 2,8|1,8 3,8";
            f['J'] = "4,0 4,8 0,8 0,6";
            f['K'] = "0,0 0,8|4,0 0,5|1,4 4,8";
            f['M'] = "0,8 0,0 2,4 4,0 4,8";
            f['N'] = "0,8 0,0 4,8 4,0";
            f['P'] = "0,8 0,0 4,0 4,4 0,4";
            f['Q'] = "0,0 4,0 4,8 0,8 0,0|2.5,6 4,9";
            f['S'] = "4,0 0,0 0,4 4,4 4,8 0,8";
            f['T'] = "0,0 4,0|2,0 2,8";
            f['U'] = "0,0 0,8 4,8 4,0";
            f['V'] = "0,0 2,8 4,0";
            f['X'] = "0,0 4,8|4,0 0,8";
            f['Y'] = "0,0 2,4 4,0|2,4 2,8";
            f['Z'] = "0,0 4,0 0,8 4,8";
            return f;
        }

        // Строки текста -> ломаные в единицах сетки, каждая строка выровнена по центру.
        public static List<List<PointF>> Layout(string text, float flat, List<int> groups)
        {
            return Layout(text, flat, groups, G);
        }

        static float LineUnits(string line)
        {
            float w = 0;
            foreach (char c in line) w += c == ' ' ? SpaceAdvance : Advance;
            return w;
        }

        // Автоперенос: однострочное сообщение разбивается на строки так, чтобы на области
        // с соотношением сторон aspect (ширина/высота) буквы получились максимально крупными.
        public static string AutoWrap(string text, float aspect)
        {
            text = text.Trim();
            if (text.IndexOf('\n') >= 0) return text;
            string[] words = text.Split(new char[] { ' ' }, StringSplitOptions.RemoveEmptyEntries);
            if (words.Length <= 1) return text;
            Func<List<string>, double> score = delegate (List<string> lines)
            {
                double maxW = 0;
                foreach (string l in lines) maxW = Math.Max(maxW, LineUnits(l) - (Advance - 4));
                double h = (lines.Count - 1) * LineHeight + 8;
                return Math.Min(aspect / maxW, 1 / h);
            };
            List<string> best = new List<string>();
            best.Add(string.Join(" ", words));
            double bestScore = score(best);
            float total = LineUnits(string.Join(" ", words));
            for (int k = 2; k <= words.Length && k <= 8; k++)
            {
                float target = total / k;
                List<string> lines = new List<string>();
                string cur = "";
                foreach (string w in words)
                {
                    string cand = cur.Length == 0 ? w : cur + " " + w;
                    if (cur.Length > 0 && LineUnits(cand) > target && lines.Count < k - 1) { lines.Add(cur); cur = w; }
                    else cur = cand;
                }
                lines.Add(cur);
                double sc = score(lines);
                if (sc > bestScore * 1.0001) { best = lines; bestScore = sc; }
            }
            return string.Join("\n", best.ToArray());
        }

        public static List<List<PointF>> Layout(string text, float flat, List<int> groups, Dictionary<char, string> font)
        {
            List<List<PointF>> res = new List<List<PointF>>();
            int letter = 0;
            string[] lines = text.Replace("\r\n", "\n").Replace('\r', '\n').Split('\n');
            for (int li = 0; li < lines.Length; li++)
            {
                string line = lines[li].ToUpperInvariant();
                float w = 0;
                foreach (char c in line) w += c == ' ' ? SpaceAdvance : Advance;
                float x = -w / 2f, y = li * LineHeight;
                foreach (char c in line)
                {
                    string def;
                    if (c != ' ' && font.TryGetValue(c, out def))
                    {
                        List<List<PointF>> g = Parse(def, x, y, flat);
                        res.AddRange(g);
                        for (int k = 0; k < g.Count; k++) groups.Add(letter);
                        letter++;
                    }
                    x += c == ' ' ? SpaceAdvance : Advance;
                }
            }
            return res;
        }
    }

    // Склейка штрихов одной буквы в непрерывный путь: на развилке курсор возвращается по уже
    // нарисованной линии и оттуда дорисовывает следующую ветку — кнопка мыши не отпускается.
    // Части буквы, которые физически не соединены (точки Ё, «!»), остаются отдельными штрихами.
    static class ContinuousPath
    {
        class Edge { public List<PointF> P; public int A, B; public bool Used; public float Len; }
        struct Cut { public int Seg; public float T; public Cut(int s, float t) { Seg = s; T = t; } }

        public static List<Stroke> MergeGroups(List<Stroke> strokes, float tol)
        {
            List<Stroke> res = new List<Stroke>();
            int i = 0;
            while (i < strokes.Count)
            {
                int g = strokes[i].Group;
                int j = i;
                List<List<PointF>> polys = new List<List<PointF>>();
                while (j < strokes.Count && (j == i || (g >= 0 && strokes[j].Group == g))) { polys.Add(strokes[j].Pts); j++; }
                foreach (List<PointF> path in Merge(polys, tol))
                {
                    Stroke st = new Stroke();
                    st.Pts = path;
                    st.Group = g;
                    res.Add(st);
                }
                i = j;
            }
            return res;
        }

        static float Dist(PointF a, PointF b) { float dx = a.X - b.X, dy = a.Y - b.Y; return (float)Math.Sqrt(dx * dx + dy * dy); }

        static PointF Project(PointF p, PointF a, PointF b, out float t)
        {
            float dx = b.X - a.X, dy = b.Y - a.Y, l2 = dx * dx + dy * dy;
            t = l2 < 1e-12f ? 0 : ((p.X - a.X) * dx + (p.Y - a.Y) * dy) / l2;
            if (t < 0) t = 0;
            if (t > 1) t = 1;
            return new PointF(a.X + dx * t, a.Y + dy * t);
        }

        static bool Intersect(PointF a, PointF b, PointF c, PointF d, out float ta, out float tc)
        {
            float rx = b.X - a.X, ry = b.Y - a.Y, sx = d.X - c.X, sy = d.Y - c.Y;
            float den = rx * sy - ry * sx;
            ta = 0; tc = 0;
            if (Math.Abs(den) < 1e-9f) return false;
            float qx = c.X - a.X, qy = c.Y - a.Y;
            ta = (qx * sy - qy * sx) / den;
            tc = (qx * ry - qy * rx) / den;
            return ta >= 0 && ta <= 1 && tc >= 0 && tc <= 1;
        }

        public static List<List<PointF>> Merge(List<List<PointF>> input, float tol)
        {
            int m = input.Count;
            List<List<PointF>> P = new List<List<PointF>>();
            List<List<Cut>> cuts = new List<List<Cut>>();
            foreach (List<PointF> q in input) { P.Add(new List<PointF>(q)); cuts.Add(new List<Cut>()); }

            // 1. Конец штриха рядом с другим штрихом — примыкание (перекладина Н, ножка R):
            //    подтягиваем конец точно на линию и режем ту линию в этом месте.
            for (int a = 0; a < m; a++)
                for (int end = 0; end < 2; end++)
                {
                    if (P[a].Count < 2) continue;
                    int ei = end == 0 ? 0 : P[a].Count - 1;
                    PointF e = P[a][ei];
                    float best = tol; int bb = -1, bs = 0; float bt = 0; PointF bq = e;
                    for (int b = 0; b < m; b++)
                    {
                        if (b == a) continue;
                        for (int k = 0; k + 1 < P[b].Count; k++)
                        {
                            float t;
                            PointF q = Project(e, P[b][k], P[b][k + 1], out t);
                            float d = Dist(e, q);
                            if (d < best) { best = d; bb = b; bs = k; bt = t; bq = q; }
                        }
                    }
                    if (bb >= 0) { P[a][ei] = bq; cuts[bb].Add(new Cut(bs, bt)); }
                }

            // 2. Пересечения штрихов (X, Ж, Ф, +): режем оба в точке пересечения.
            for (int a = 0; a < m; a++)
                for (int b = a + 1; b < m; b++)
                    for (int k = 0; k + 1 < P[a].Count; k++)
                        for (int l = 0; l + 1 < P[b].Count; l++)
                        {
                            float ta, tb;
                            if (Intersect(P[a][k], P[a][k + 1], P[b][l], P[b][l + 1], out ta, out tb))
                            {
                                cuts[a].Add(new Cut(k, ta));
                                cuts[b].Add(new Cut(l, tb));
                            }
                        }

            // 3. Граф: узлы — концы и точки разреза, рёбра — куски линий между ними.
            List<PointF> nodes = new List<PointF>();
            List<Edge> edges = new List<Edge>();
            float eps = Math.Max(0.5f, tol * 0.5f);
            for (int a = 0; a < m; a++)
            {
                List<PointF> p = P[a];
                if (p.Count < 2) continue;
                List<Cut> cs = cuts[a];
                cs.Sort(delegate (Cut u, Cut v) { return u.Seg != v.Seg ? u.Seg.CompareTo(v.Seg) : u.T.CompareTo(v.T); });
                List<PointF> cur = new List<PointF>();
                cur.Add(p[0]);
                int ci = 0;
                for (int k = 0; k + 1 < p.Count; k++)
                {
                    while (ci < cs.Count && cs[ci].Seg == k)
                    {
                        float t = cs[ci].T;
                        ci++;
                        PointF q = new PointF(p[k].X + (p[k + 1].X - p[k].X) * t, p[k].Y + (p[k + 1].Y - p[k].Y) * t);
                        if (Dist(cur[cur.Count - 1], q) < 1e-3f)
                        {
                            // разрез ровно в вершине — всё равно делим линию в этой точке
                            if (cur.Count >= 2) { AddEdge(cur, nodes, edges, eps); cur = new List<PointF>(); cur.Add(q); }
                            continue;
                        }
                        cur.Add(q);
                        AddEdge(cur, nodes, edges, eps);
                        cur = new List<PointF>();
                        cur.Add(q);
                    }
                    if (Dist(cur[cur.Count - 1], p[k + 1]) >= 1e-3f) cur.Add(p[k + 1]);
                }
                AddEdge(cur, nodes, edges, eps);
            }

            // 4. Обход каждой связной части одним путём.
            List<int>[] adj = new List<int>[nodes.Count];
            for (int i = 0; i < nodes.Count; i++) adj[i] = new List<int>();
            for (int i = 0; i < edges.Count; i++)
            {
                adj[edges[i].A].Add(i);
                if (edges[i].B != edges[i].A) adj[edges[i].B].Add(i);
            }
            List<List<PointF>> result = new List<List<PointF>>();
            while (true)
            {
                int first = -1;
                for (int i = 0; i < edges.Count; i++) if (!edges[i].Used) { first = i; break; }
                if (first < 0) break;
                List<int> comp = Component(edges[first].A, adj, edges);
                int start = PickStart(comp, adj, edges, nodes);
                List<PointF> path = Walk(start, adj, edges, nodes);
                if (path.Count >= 2) result.Add(path);
            }
            return result;
        }

        static void AddEdge(List<PointF> pts, List<PointF> nodes, List<Edge> edges, float eps)
        {
            if (pts.Count < 2) return;
            float len = 0;
            for (int i = 1; i < pts.Count; i++) len += Dist(pts[i - 1], pts[i]);
            int a = Node(pts[0], nodes, eps), b = Node(pts[pts.Count - 1], nodes, eps);
            if (a == b && len < 2 * eps) return;
            pts[0] = nodes[a];
            pts[pts.Count - 1] = nodes[b];
            Edge e = new Edge();
            e.P = pts; e.A = a; e.B = b; e.Len = len;
            edges.Add(e);
        }

        static int Node(PointF p, List<PointF> nodes, float eps)
        {
            for (int i = 0; i < nodes.Count; i++) if (Dist(nodes[i], p) <= eps) return i;
            nodes.Add(p);
            return nodes.Count - 1;
        }

        static int Degree(int n, List<int>[] adj, List<Edge> edges, int except)
        {
            int d = 0;
            foreach (int e in adj[n])
            {
                if (e == except || edges[e].Used) continue;
                d += edges[e].A == edges[e].B ? 2 : 1;
            }
            return d;
        }

        static List<int> Component(int s, List<int>[] adj, List<Edge> edges)
        {
            List<int> res = new List<int>();
            HashSet<int> seen = new HashSet<int>();
            Stack<int> st = new Stack<int>();
            st.Push(s); seen.Add(s);
            while (st.Count > 0)
            {
                int n = st.Pop();
                res.Add(n);
                foreach (int e in adj[n])
                {
                    if (edges[e].Used) continue;
                    int f = edges[e].A == n ? edges[e].B : edges[e].A;
                    if (seen.Add(f)) st.Push(f);
                }
            }
            return res;
        }

        // Старт: свободный конец (как начинают писать), левее-выше; иначе узел нечётной степени; иначе любой.
        static int PickStart(List<int> comp, List<int>[] adj, List<Edge> edges, List<PointF> nodes)
        {
            int best = -1, bestRank = int.MaxValue; float bestKey = float.MaxValue;
            foreach (int n in comp)
            {
                int d = Degree(n, adj, edges, -1);
                if (d == 0) continue;
                int rank = d == 1 ? 0 : (d % 2 == 1 ? 1 : 2);
                float key = nodes[n].X + nodes[n].Y;
                if (rank < bestRank || (rank == bestRank && key < bestKey)) { best = n; bestRank = rank; bestKey = key; }
            }
            return best < 0 ? comp[0] : best;
        }

        // Тупиковые ветки — сначала (короткие вперёд), чтобы длинная ветка шла последней и её не надо было проходить обратно.
        static int Choose(int cur, List<int>[] adj, List<Edge> edges)
        {
            int best = -1; bool bestDead = false; float bestLen = float.MaxValue;
            foreach (int e in adj[cur])
            {
                if (edges[e].Used) continue;
                int far = edges[e].A == cur ? edges[e].B : edges[e].A;
                bool dead = far != cur && Degree(far, adj, edges, e) == 0;
                if (best < 0 || (dead && !bestDead) || (dead == bestDead && edges[e].Len < bestLen))
                { best = e; bestDead = dead; bestLen = edges[e].Len; }
            }
            return best;
        }

        static void Append(List<PointF> dst, List<PointF> pts, bool forward)
        {
            if (forward) for (int i = 1; i < pts.Count; i++) dst.Add(pts[i]);
            else for (int i = pts.Count - 2; i >= 0; i--) dst.Add(pts[i]);
        }

        static List<PointF> Walk(int start, List<int>[] adj, List<Edge> edges, List<PointF> nodes)
        {
            List<PointF> path = new List<PointF>();
            path.Add(nodes[start]);
            List<PointF> back = new List<PointF>();          // возврат по линии — добавляется, только если дальше есть что рисовать
            Stack<int[]> stack = new Stack<int[]>();         // {ребро, узел откуда пришли}
            int cur = start;
            while (true)
            {
                int e = Choose(cur, adj, edges);
                if (e >= 0)
                {
                    path.AddRange(back);
                    back.Clear();
                    Edge ed = edges[e];
                    ed.Used = true;
                    bool fwd = ed.A == cur;
                    Append(path, ed.P, fwd);
                    stack.Push(new int[] { e, cur });
                    cur = fwd ? ed.B : ed.A;
                }
                else
                {
                    if (stack.Count == 0) break;
                    int[] top = stack.Pop();
                    Edge ed = edges[top[0]];
                    if (ed.A != ed.B) Append(back, ed.P, ed.A != top[1]);
                    cur = top[1];
                }
            }
            return path;
        }
    }

    static class VectorText
    {
        // ---------- Тестовые фигуры без шрифта (координаты в квадрате 0..1, y вниз)
        public static List<Stroke> BuildTest(int kind, RectangleF target, float marginPct, float flatPx, bool continuous)
        {
            if (kind == 2) return BuildSingleLine("HELLO\nWORLD", target, marginPct, flatPx, StrokeFont.TestFont, continuous);
            if (kind == 3) return BuildSingleLine("THE QUICK BROWN FOX JUMPS OVER THE LAZY DOG", target, marginPct, flatPx, StrokeFont.TestFont, continuous);
            if (kind == 4)
            {
                // Тест частоты точек: два круга с точно заданным временем обхода.
                // Игра соединяет взятые точки прямыми, поэтому круг выйдет многоугольником:
                // углов на внешнем (0.5 с) = частота × 0.5, на внутреннем (0.25 с) = частота × 0.25.
                List<Stroke> circles = new List<Stroke>();
                float mrg = Math.Max(0f, Math.Min(0.45f, marginPct / 100f));
                float radius = Math.Min(target.Width, target.Height) * (1 - 2 * mrg) / 2f;
                float cx = target.X + target.Width / 2f, cy = target.Y + target.Height / 2f;
                double[] durations = { 0.5, 0.25 };
                float[] radii = { radius, radius * 0.5f };
                for (int c = 0; c < 2; c++)
                {
                    Stroke st = new Stroke();
                    st.Group = c;
                    st.DurationSec = durations[c];
                    int n = 360;
                    for (int i = 0; i <= n; i++)
                    {
                        double a = -Math.PI / 2 + 2 * Math.PI * i / n;
                        st.Pts.Add(new PointF(cx + radii[c] * (float)Math.Cos(a), cy + radii[c] * (float)Math.Sin(a)));
                    }
                    circles.Add(st);
                }
                return circles;
            }
            List<List<PointF>> u = new List<List<PointF>>();
            float m = Math.Max(0f, Math.Min(0.45f, marginPct / 100f));
            float side = Math.Min(target.Width, target.Height) * (1 - 2 * m);
            float ox = target.X + (target.Width - side) / 2f, oy = target.Y + (target.Height - side) / 2f;
            if (kind == 0) // 3 линии
            {
                u.Add(Pts(0.0f, 0.1f, 1.0f, 0.1f));               // горизонталь
                u.Add(Pts(0.15f, 0.3f, 0.15f, 1.0f));             // вертикаль
                u.Add(Pts(0.35f, 1.0f, 1.0f, 0.3f));              // диагональ
            }
            else if (kind == 1) // квадрат и круг
            {
                u.Add(Pts(0.0f, 0.0f, 0.45f, 0.0f, 0.45f, 0.45f, 0.0f, 0.45f, 0.0f, 0.0f));
                List<PointF> c = new List<PointF>();
                float cx = 0.75f, cy = 0.75f, r = 0.24f;
                double rpx = r * side, step = 2 * Math.Acos(Math.Max(-1.0, 1.0 - Math.Max(0.05, flatPx) / rpx));
                int n = Math.Max(72, Math.Min(2000, (int)Math.Ceiling(2 * Math.PI / Math.Max(1e-3, step))));
                for (int i = 0; i <= n; i++)
                {
                    double a = -Math.PI / 2 + 2 * Math.PI * i / n;
                    c.Add(new PointF(cx + r * (float)Math.Cos(a), cy + r * (float)Math.Sin(a)));
                }
                u.Add(c);
            }
            List<Stroke> res = new List<Stroke>();
            for (int i = 0; i < u.Count; i++)
            {
                Stroke st = new Stroke();
                st.Group = i;
                foreach (PointF q in u[i]) st.Pts.Add(new PointF(ox + q.X * side, oy + q.Y * side));
                res.Add(st);
            }
            return res;
        }

        static List<PointF> Pts(params float[] xy)
        {
            List<PointF> l = new List<PointF>();
            for (int i = 0; i + 1 < xy.Length; i += 2) l.Add(new PointF(xy[i], xy[i + 1]));
            return l;
        }

        // kind: 0 = однолинейный шрифт, 1 = системный, 2.. = тестовые фигуры
        public static List<Stroke> BuildAny(int kind, string text, string family, FontStyle style, RectangleF target,
            float margin, float flat, bool outline, bool fill, float fillStep, bool continuous)
        {
            if (kind >= 2) return BuildTest(kind - 2, target, margin, flat, continuous);
            if (kind == 0) return BuildSingleLine(text, target, margin, flat, null, continuous);
            return Build(text, family, style, target, margin, flat, outline, fill, fillStep);
        }

        // Высота букв последнего построения однолинейным шрифтом, px (0 — не однолинейный).
        public static float LastLetterPx;

        // Однолинейный шрифт: буквы рисуются в порядке письма, слева направо.
        public static List<Stroke> BuildSingleLine(string text, RectangleF target, float marginPct, float flatPx,
            Dictionary<char, string> font, bool continuous)
        {
            if (font == null) font = StrokeFont.Default;
            List<Stroke> result = new List<Stroke>();
            LastLetterPx = 0;
            if (text == null || text.Trim().Length == 0 || target.Width < 2 || target.Height < 2) return result;
            float mm = Math.Max(0f, Math.Min(0.45f, marginPct / 100f));
            text = StrokeFont.AutoWrap(text.Replace("\r\n", "\n").Replace('\r', '\n'), (target.Width * (1 - 2 * mm)) / (target.Height * (1 - 2 * mm)));
            // 1-й проход — узнать масштаб, 2-й — разбить дуги с точностью flatPx в пикселях холста.
            float x0, y0, x1, y1;
            List<int> groups = new List<int>();
            List<List<PointF>> raw = StrokeFont.Layout(text, 0.05f, groups, font);
            if (raw.Count == 0) return result;
            float s = Fit(raw, target, marginPct, out x0, out y0, out x1, out y1);
            groups.Clear();
            raw = StrokeFont.Layout(text, Math.Max(0.02f, flatPx) / s, groups, font);
            s = Fit(raw, target, marginPct, out x0, out y0, out x1, out y1);
            LastLetterPx = 8 * s; // высота заглавной буквы на экране
            float cx = target.X + target.Width / 2f, cy = target.Y + target.Height / 2f;
            float bcx = (x0 + x1) / 2f, bcy = (y0 + y1) / 2f;
            for (int i = 0; i < raw.Count; i++)
            {
                Stroke st = new Stroke();
                st.Group = groups[i];
                foreach (PointF q in raw[i]) st.Pts.Add(new PointF(cx + (q.X - bcx) * s, cy + (q.Y - bcy) * s));
                result.Add(st);
            }
            // Допуск примыкания — 0.35 клетки сетки шрифта (буква 4×8 клеток).
            if (continuous) result = ContinuousPath.MergeGroups(result, Math.Max(1.5f, 0.35f * s));
            return result;
        }

        static float Fit(List<List<PointF>> raw, RectangleF target, float marginPct, out float x0, out float y0, out float x1, out float y1)
        {
            x0 = float.MaxValue; y0 = float.MaxValue; x1 = float.MinValue; y1 = float.MinValue;
            foreach (List<PointF> pl in raw)
                foreach (PointF q in pl) { x0 = Math.Min(x0, q.X); y0 = Math.Min(y0, q.Y); x1 = Math.Max(x1, q.X); y1 = Math.Max(y1, q.Y); }
            float bw = Math.Max(0.001f, x1 - x0), bh = Math.Max(0.001f, y1 - y0);
            float m = Math.Max(0f, Math.Min(0.45f, marginPct / 100f));
            return Math.Max(1e-4f, Math.Min(target.Width * (1 - 2 * m) / bw, target.Height * (1 - 2 * m) / bh));
        }

        public static List<Stroke> Build(string text, string family, FontStyle style, RectangleF target,
            float marginPct, float flat, bool outline, bool fill, float fillStep)
        {
            List<Stroke> result = new List<Stroke>();
            if (text == null || text.Trim().Length == 0 || target.Width < 2 || target.Height < 2) return result;
            if (!outline && !fill) return result;
            text = text.Replace("\r\n", "\n").Replace('\r', '\n');

            List<Stroke> polys = new List<Stroke>();
            using (GraphicsPath gp = new GraphicsPath(FillMode.Alternate))
            using (FontFamily ff = new FontFamily(family))
            using (StringFormat sf = new StringFormat(StringFormat.GenericTypographic))
            {
                sf.Alignment = StringAlignment.Center;
                sf.FormatFlags |= StringFormatFlags.NoWrap | StringFormatFlags.NoClip;
                gp.AddString(text, ff, (int)style, 100f, new RectangleF(-50000, 0, 100000, 100000), sf);
                if (gp.PointCount == 0) return result;

                RectangleF b = gp.GetBounds();
                if (b.Width <= 0 || b.Height <= 0) return result;
                float m = Math.Max(0f, Math.Min(0.45f, marginPct / 100f));
                float aw = target.Width * (1 - 2 * m), ah = target.Height * (1 - 2 * m);
                float s = Math.Min(aw / b.Width, ah / b.Height);
                using (Matrix mx = new Matrix())
                {
                    mx.Translate(target.X + target.Width / 2f, target.Y + target.Height / 2f);
                    mx.Scale(s, s);
                    mx.Translate(-(b.X + b.Width / 2f), -(b.Y + b.Height / 2f));
                    gp.Transform(mx);
                }
                using (Matrix id = new Matrix()) gp.Flatten(id, Math.Max(0.02f, flat));

                PointF[] pts = gp.PathPoints;
                byte[] tp = gp.PathTypes;
                Stroke cur = null;
                for (int i = 0; i < pts.Length; i++)
                {
                    if ((tp[i] & 7) == 0 || cur == null)
                    {
                        if (cur != null) Finish(cur, polys);
                        cur = new Stroke();
                        cur.Closed = true;
                    }
                    PointF q = pts[i];
                    if (cur.Pts.Count == 0 || Dist2(cur.Pts[cur.Pts.Count - 1], q) > 0.0001f) cur.Pts.Add(q);
                    if ((tp[i] & 0x80) != 0) { Finish(cur, polys); cur = null; }
                }
                if (cur != null) Finish(cur, polys);
            }

            PointF start = new PointF(target.Left, target.Top);
            if (outline)
            {
                List<Stroke> o = Order(polys, ref start);
                result.AddRange(o);
            }
            if (fill)
            {
                List<Stroke> h = Hatch(polys, Math.Max(0.5f, fillStep));
                result.AddRange(Order(h, ref start));
            }
            return result;
        }

        static void Finish(Stroke s, List<Stroke> list)
        {
            if (s.Pts.Count < 2) return;
            if (Dist2(s.Pts[0], s.Pts[s.Pts.Count - 1]) > 0.0001f) s.Pts.Add(s.Pts[0]);
            list.Add(s);
        }

        static float Dist2(PointF a, PointF b) { float dx = a.X - b.X, dy = a.Y - b.Y; return dx * dx + dy * dy; }

        // Штриховка горизонтальными линиями (правило чёт-нечет, как у шрифтов).
        static List<Stroke> Hatch(List<Stroke> polys, float step)
        {
            List<Stroke> res = new List<Stroke>();
            if (polys.Count == 0) return res;
            float minY = float.MaxValue, maxY = float.MinValue;
            foreach (Stroke p in polys) foreach (PointF q in p.Pts) { if (q.Y < minY) minY = q.Y; if (q.Y > maxY) maxY = q.Y; }
            List<float> xs = new List<float>();
            bool flip = false;
            for (float y = minY + step / 2f; y < maxY; y += step)
            {
                xs.Clear();
                foreach (Stroke p in polys)
                {
                    List<PointF> v = p.Pts;
                    for (int i = 0; i + 1 < v.Count; i++)
                    {
                        PointF a = v[i], c = v[i + 1];
                        if ((a.Y <= y && c.Y > y) || (c.Y <= y && a.Y > y))
                            xs.Add(a.X + (y - a.Y) * (c.X - a.X) / (c.Y - a.Y));
                    }
                }
                xs.Sort();
                for (int k = 0; k + 1 < xs.Count; k += 2)
                {
                    if (xs[k + 1] - xs[k] < 1f) continue;
                    Stroke s = new Stroke();
                    if (flip) { s.Pts.Add(new PointF(xs[k + 1], y)); s.Pts.Add(new PointF(xs[k], y)); }
                    else { s.Pts.Add(new PointF(xs[k], y)); s.Pts.Add(new PointF(xs[k + 1], y)); }
                    res.Add(s);
                }
                flip = !flip;
            }
            return res;
        }

        // Жадная сортировка штрихов по близости (меньше холостых перемещений).
        static List<Stroke> Order(List<Stroke> list, ref PointF cur)
        {
            List<Stroke> res = new List<Stroke>();
            List<Stroke> rem = new List<Stroke>(list);
            while (rem.Count > 0)
            {
                int bi = 0, bk = 0; bool brev = false; float bd = float.MaxValue;
                for (int i = 0; i < rem.Count; i++)
                {
                    List<PointF> p = rem[i].Pts;
                    if (rem[i].Closed)
                    {
                        for (int k = 0; k < p.Count - 1; k++)
                        {
                            float d = Dist2(cur, p[k]);
                            if (d < bd) { bd = d; bi = i; bk = k; brev = false; }
                        }
                    }
                    else
                    {
                        float d0 = Dist2(cur, p[0]), d1 = Dist2(cur, p[p.Count - 1]);
                        if (d0 < bd) { bd = d0; bi = i; bk = 0; brev = false; }
                        if (d1 < bd) { bd = d1; bi = i; bk = 0; brev = true; }
                    }
                }
                Stroke s = rem[bi];
                rem.RemoveAt(bi);
                if (s.Closed && bk > 0)
                {
                    List<PointF> u = s.Pts.GetRange(0, s.Pts.Count - 1);
                    List<PointF> np = new List<PointF>(s.Pts.Count);
                    np.AddRange(u.GetRange(bk, u.Count - bk));
                    np.AddRange(u.GetRange(0, bk));
                    np.Add(u[bk]);
                    s.Pts = np;
                }
                else if (brev) s.Pts.Reverse();
                res.Add(s);
                cur = s.Pts[s.Pts.Count - 1];
            }
            return res;
        }
    }

    // ------------------------------------------------------------------ Поиск объекта на экране
    class DetectParams
    {
        public Color Color;
        public int Tol;
        public bool Square;
        public Bitmap Template;
        public int TplThr;
    }

    static class Detector
    {
        public static Bitmap Capture(out Rectangle vs)
        {
            vs = SystemInformation.VirtualScreen;
            Bitmap bmp = new Bitmap(vs.Width, vs.Height, PixelFormat.Format32bppArgb);
            using (Graphics g = Graphics.FromImage(bmp))
                g.CopyFromScreen(vs.Left, vs.Top, 0, 0, vs.Size, CopyPixelOperation.SourceCopy);
            return bmp;
        }

        public static int[] Pixels(Bitmap b)
        {
            int w = b.Width, h = b.Height;
            BitmapData d = b.LockBits(new Rectangle(0, 0, w, h), ImageLockMode.ReadOnly, PixelFormat.Format32bppArgb);
            int[] a = new int[w * h];
            try
            {
                for (int y = 0; y < h; y++) Marshal.Copy(IntPtr.Add(d.Scan0, y * d.Stride), a, y * w, w);
            }
            finally { b.UnlockBits(d); }
            return a;
        }

        public static Color PixelAt(Point p)
        {
            using (Bitmap b = new Bitmap(1, 1, PixelFormat.Format32bppArgb))
            {
                using (Graphics g = Graphics.FromImage(b)) g.CopyFromScreen(p.X, p.Y, 0, 0, new Size(1, 1));
                return b.GetPixel(0, 0);
            }
        }

        // method: 1 = по цвету, 2 = по шаблону
        public static Rectangle? Detect(int method, DetectParams p, out string msg)
        {
            Rectangle vs;
            using (Bitmap shot = Capture(out vs))
            {
                if (method == 1) return ByColor(shot, vs, p.Color, p.Tol, p.Square, out msg);
                if (method == 2)
                {
                    if (p.Template == null) { msg = "шаблон не загружен"; return null; }
                    return ByTemplate(shot, vs, p.Template, p.TplThr, out msg);
                }
            }
            msg = "ручной режим — поиск не выполняется";
            return null;
        }

        static Rectangle? ByColor(Bitmap shot, Rectangle vs, Color c, int tol, bool square, out string msg)
        {
            int w = shot.Width, h = shot.Height;
            int[] px = Pixels(shot);
            byte[] m = new byte[w * h];
            int cr = c.R, cg = c.G, cb = c.B;
            for (int i = 0; i < px.Length; i++)
            {
                int v = px[i];
                if (Math.Abs(((v >> 16) & 255) - cr) <= tol && Math.Abs(((v >> 8) & 255) - cg) <= tol && Math.Abs((v & 255) - cb) <= tol)
                    m[i] = 1;
            }
            int[] st = new int[w * h];
            long bestCnt = 0;
            Rectangle best = Rectangle.Empty;
            for (int i = 0; i < m.Length; i++)
            {
                if (m[i] != 1) continue;
                int sp = 0; st[sp++] = i; m[i] = 2;
                int cnt = 0, x0 = w, y0 = h, x1 = -1, y1 = -1;
                while (sp > 0)
                {
                    int j = st[--sp];
                    int x = j % w, y = j / w;
                    cnt++;
                    if (x < x0) x0 = x; if (x > x1) x1 = x; if (y < y0) y0 = y; if (y > y1) y1 = y;
                    if (x > 0 && m[j - 1] == 1) { m[j - 1] = 2; st[sp++] = j - 1; }
                    if (x < w - 1 && m[j + 1] == 1) { m[j + 1] = 2; st[sp++] = j + 1; }
                    if (y > 0 && m[j - w] == 1) { m[j - w] = 2; st[sp++] = j - w; }
                    if (y < h - 1 && m[j + w] == 1) { m[j + w] = 2; st[sp++] = j + w; }
                }
                int bw = x1 - x0 + 1, bh = y1 - y0 + 1;
                if (bw < 20 || bh < 20) continue;
                if (cnt / (double)((long)bw * bh) < 0.5) continue;
                if (square) { double ar = bw / (double)bh; if (ar < 0.8 || ar > 1.25) continue; }
                if (cnt > bestCnt) { bestCnt = cnt; best = new Rectangle(x0, y0, bw, bh); }
            }
            if (bestCnt == 0) { msg = "нет подходящей области такого цвета"; return null; }
            msg = "найдено по цвету";
            return new Rectangle(best.X + vs.X, best.Y + vs.Y, best.Width, best.Height);
        }

        static int[] Gray(Bitmap b)
        {
            int[] p = Pixels(b);
            int[] g = new int[p.Length];
            for (int i = 0; i < p.Length; i++)
            {
                int v = p[i];
                g[i] = (((v >> 16) & 255) * 77 + ((v >> 8) & 255) * 150 + (v & 255) * 29) >> 8;
            }
            return g;
        }

        static int[] Down(int[] g, int w, int h, int f, out int dw, out int dh)
        {
            dw = w / f; dh = h / f;
            int[] r = new int[dw * dh];
            int ff = f * f;
            for (int y = 0; y < dh; y++)
                for (int x = 0; x < dw; x++)
                {
                    int s = 0;
                    for (int yy = 0; yy < f; yy++)
                    {
                        int row = (y * f + yy) * w + x * f;
                        for (int xx = 0; xx < f; xx++) s += g[row + xx];
                    }
                    r[y * dw + x] = s / ff;
                }
            return r;
        }

        static Rectangle? ByTemplate(Bitmap shot, Rectangle vs, Bitmap tpl, int thr, out string msg)
        {
            int sw = shot.Width, sh = shot.Height, tw = tpl.Width, th = tpl.Height;
            if (tw > sw || th > sh || tw < 4 || th < 4) { msg = "некорректный размер шаблона"; return null; }
            int[] S = Gray(shot), T = Gray(tpl);

            // 1) грубый поиск на уменьшенных изображениях
            int f = Math.Max(1, Math.Min(tw, th) / 32);
            int csw, csh, ctw, cth;
            int[] cS = Down(S, sw, sh, f, out csw, out csh);
            int[] cT = Down(T, tw, th, f, out ctw, out cth);
            int step = Math.Max(1, (int)Math.Sqrt(ctw * cth / 1500.0));
            List<int> lo = new List<int>(), lv = new List<int>();
            for (int y = 0; y < cth; y += step)
                for (int x = 0; x < ctw; x += step) { lo.Add(y * csw + x); lv.Add(cT[y * ctw + x]); }
            int[] off = lo.ToArray(), val = lv.ToArray();
            int ns = off.Length;
            long gBest = long.MaxValue; int gx = 0, gy = 0;
            object lk = new object();
            int maxX = csw - ctw;
            Parallel.For(0, csh - cth + 1, y =>
            {
                long lb = long.MaxValue; int lx = 0;
                int row = y * csw;
                for (int x = 0; x <= maxX; x++)
                {
                    int b0 = row + x;
                    long sum = 0;
                    for (int k = 0; k < ns; k++)
                    {
                        int d = cS[b0 + off[k]] - val[k];
                        sum += d < 0 ? -d : d;
                        if (sum >= lb) break;
                    }
                    if (sum < lb) { lb = sum; lx = x; }
                }
                lock (lk) { if (lb < gBest) { gBest = lb; gx = lx; gy = y; } }
            });

            // 2) уточнение в полном разрешении
            int step2 = Math.Max(1, (int)Math.Sqrt(tw * th / 4000.0));
            List<int> fo = new List<int>(), fv = new List<int>();
            for (int y = 0; y < th; y += step2)
                for (int x = 0; x < tw; x += step2) { fo.Add(y * sw + x); fv.Add(T[y * tw + x]); }
            int[] off2 = fo.ToArray(), val2 = fv.ToArray();
            int r = f + 1;
            long best = long.MaxValue; int bx = 0, by = 0;
            for (int y = Math.Max(0, gy * f - r); y <= Math.Min(sh - th, gy * f + r); y++)
                for (int x = Math.Max(0, gx * f - r); x <= Math.Min(sw - tw, gx * f + r); x++)
                {
                    int b0 = y * sw + x;
                    long sum = 0;
                    for (int k = 0; k < off2.Length; k++)
                    {
                        int d = S[b0 + off2[k]] - val2[k];
                        sum += d < 0 ? -d : d;
                        if (sum >= best) break;
                    }
                    if (sum < best) { best = sum; bx = x; by = y; }
                }
            double score = best / (double)off2.Length;
            if (score > thr) { msg = "лучшее совпадение " + score.ToString("0.0") + " хуже порога " + thr; return null; }
            msg = "найдено по шаблону (отличие " + score.ToString("0.0") + ")";
            return new Rectangle(bx + vs.X, by + vs.Y, tw, th);
        }
    }

    // ------------------------------------------------------------------ Ручное выделение области
    class SelectForm : Form
    {
        readonly Bitmap shot;
        readonly Rectangle vs;
        Point a;
        Rectangle sel;
        bool drag;
        public Rectangle Result { get; private set; }
        public Rectangle LocalSel { get; private set; }

        public SelectForm(Bitmap shot, Rectangle vs)
        {
            this.shot = shot; this.vs = vs;
            FormBorderStyle = FormBorderStyle.None;
            StartPosition = FormStartPosition.Manual;
            Bounds = vs;
            TopMost = true;
            ShowInTaskbar = false;
            DoubleBuffered = true;
            Cursor = Cursors.Cross;
            KeyPreview = true;
        }

        protected override void OnShown(EventArgs e) { base.OnShown(e); Bounds = vs; Activate(); }

        protected override void OnKeyDown(KeyEventArgs e)
        {
            if (e.KeyCode == Keys.Escape) { DialogResult = DialogResult.Cancel; Close(); }
        }

        protected override void OnMouseDown(MouseEventArgs e)
        {
            if (e.Button == MouseButtons.Right) { DialogResult = DialogResult.Cancel; Close(); return; }
            if (e.Button != MouseButtons.Left) return;
            drag = true; a = e.Location; sel = new Rectangle(a, Size.Empty); Invalidate();
        }

        protected override void OnMouseMove(MouseEventArgs e)
        {
            if (!drag) return;
            sel = MakeRect(a, e.Location, (ModifierKeys & Keys.Shift) != 0);
            Invalidate();
        }

        protected override void OnMouseUp(MouseEventArgs e)
        {
            if (!drag) return;
            drag = false;
            sel = MakeRect(a, e.Location, (ModifierKeys & Keys.Shift) != 0);
            if (sel.Width >= 3 && sel.Height >= 3)
            {
                LocalSel = sel;
                Result = new Rectangle(sel.X + vs.X, sel.Y + vs.Y, sel.Width, sel.Height);
                DialogResult = DialogResult.OK;
                Close();
            }
        }

        static Rectangle MakeRect(Point a, Point b, bool square)
        {
            int dx = b.X - a.X, dy = b.Y - a.Y;
            if (square)
            {
                int s = Math.Max(Math.Abs(dx), Math.Abs(dy));
                dx = (dx < 0 ? -1 : 1) * s;
                dy = (dy < 0 ? -1 : 1) * s;
            }
            return Rectangle.FromLTRB(Math.Min(a.X, a.X + dx), Math.Min(a.Y, a.Y + dy), Math.Max(a.X, a.X + dx), Math.Max(a.Y, a.Y + dy));
        }

        protected override void OnPaintBackground(PaintEventArgs e) { }

        protected override void OnPaint(PaintEventArgs e)
        {
            Graphics g = e.Graphics;
            Rectangle all = new Rectangle(0, 0, shot.Width, shot.Height);
            g.DrawImage(shot, all, all, GraphicsUnit.Pixel);
            using (SolidBrush b = new SolidBrush(Color.FromArgb(120, 0, 0, 0))) g.FillRectangle(b, ClientRectangle);
            if (sel.Width > 0 && sel.Height > 0)
            {
                g.DrawImage(shot, sel, sel, GraphicsUnit.Pixel);
                using (Pen p = new Pen(Color.Red, 2)) g.DrawRectangle(p, sel);
                g.DrawString(sel.Width + " x " + sel.Height, Font, Brushes.Yellow, sel.X, sel.Bottom + 4);
            }
            Rectangle pr = Screen.PrimaryScreen.Bounds;
            using (Font f = new Font("Segoe UI", 14f, FontStyle.Bold, GraphicsUnit.Pixel))
                g.DrawString("Выделите холст мышью.  Shift — квадрат,  Esc / ПКМ — отмена", f, Brushes.White, pr.X - vs.X + 20, pr.Y - vs.Y + 20);
        }
    }

    // ------------------------------------------------------------------ Главное окно
    class Job
    {
        public string Text, Family;
        public FontStyle Style;
        public float Margin, Flat, FillStep;
        public bool Outline, Fill;
        public int FontKind;
        public bool Continuous;
        public int Method;
        public bool AutoFind, Block, Minimize;
        public double Delay;
        public Rectangle Rect;
        public DetectParams Det;
        public DrawSettings Draw;
    }

    class MainForm : Form
    {
        TextBox txt;
        Button btnFont, btnFind, btnSelect, btnPick, btnTpl, btnDraw, btnStop;
        Label lblFont, lblTpl, lblStatus, lblInfo;
        ComboBox cmbTickPreset, cmbMethod, cmbMod, cmbMove, cmbFontKind, cmbRelease, cmbButton;
        Panel pnlColor;
        NumericUpDown numTol, numTplThr, numX, numY, numW, numH;
        NumericUpDown numTickHz, numTickStep, numTickHold, numSpeed, numPause, numPress, numCorner, numKeyMs, numMargin, numFlat, numFillStep, numDelay;
        CheckBox chkVertex, chkTick, chkContinuous, chkSquare, chkAutoFind, chkInstant, chkOutline, chkFill, chkBlock, chkMin;
        PictureBox pic;
        System.Windows.Forms.Timer rebuildTimer, pickTimer;
        int pickLeft;

        string fontFamily = "Arial";
        FontStyle fontStyle = FontStyle.Bold;
        Color targetColor = Color.White;
        Bitmap template;
        List<Stroke> previewStrokes = new List<Stroke>();

        volatile bool busy;
        Drawer drawer;
        InputGuard guard;
        bool loading;

        static string Dir { get { return AppDomain.CurrentDomain.BaseDirectory; } }
        static string IniPath { get { return Path.Combine(Dir, "VectorDraw.ini"); } }
        static string TplPath { get { return Path.Combine(Dir, "template.png"); } }

        public MainForm()
        {
            SuspendLayout();
            AutoScaleDimensions = new SizeF(96F, 96F);
            AutoScaleMode = AutoScaleMode.Dpi;
            Text = "VectorDraw — векторный текст мышью";
            FormBorderStyle = FormBorderStyle.FixedSingle;
            MaximizeBox = false;
            ClientSize = new Size(776, 692);
            Font = new Font("Segoe UI", 9f);
            StartPosition = FormStartPosition.CenterScreen;

            // --- Текст
            GroupBox gText = G("Текст", 8, 6, 390, 120);
            txt = new TextBox();
            txt.Multiline = true; txt.AcceptsReturn = true; txt.ScrollBars = ScrollBars.Vertical;
            txt.Location = new Point(10, 20); txt.Size = new Size(370, 60);
            txt.Font = new Font("Segoe UI", 11f);
            txt.Text = "Hello";
            gText.Controls.Add(txt);
            cmbFontKind = Cmb(gText, 10, 87, 150, new string[] { "Однолинейный", "Системный (контур)", "Тест: 3 линии", "Тест: квадрат и круг", "Тест: HELLO WORLD", "Тест: длинный текст", "Тест: частота точек" });
            cmbFontKind.SelectedIndexChanged += delegate { UpdateButtons(); if (!loading) RebuildPreview(); };
            btnFont = B(gText, "Шрифт...", 166, 86, 80, BtnFont_Click);
            lblFont = L(gText, "", 252, 86);

            // --- Холст
            GroupBox gCanvas = G("Холст (объект на экране)", 8, 130, 390, 222);
            L(gCanvas, "Поиск:", 10, 20);
            cmbMethod = Cmb(gCanvas, 60, 20, 140, new string[] { "Вручную (координаты)", "По цвету", "По шаблону" });
            btnFind = B(gCanvas, "Найти", 206, 19, 80, BtnFind_Click);
            btnSelect = B(gCanvas, "Выделить...", 290, 19, 90, BtnSelect_Click);

            L(gCanvas, "Цвет:", 10, 50);
            pnlColor = new Panel(); pnlColor.Location = new Point(60, 51); pnlColor.Size = new Size(30, 22);
            pnlColor.BorderStyle = BorderStyle.FixedSingle; pnlColor.Cursor = Cursors.Hand;
            pnlColor.Click += PnlColor_Click;
            gCanvas.Controls.Add(pnlColor);
            btnPick = B(gCanvas, "Пипетка (3 с)", 96, 49, 110, BtnPick_Click);
            L(gCanvas, "Допуск:", 214, 50);
            numTol = N(gCanvas, 270, 50, 55, 0, 255, 30, 0);

            chkSquare = C(gCanvas, "Только почти квадратные области", 10, 78, 300, true);

            btnTpl = B(gCanvas, "Загрузить шаблон...", 10, 104, 150, BtnTpl_Click);
            L(gCanvas, "Порог:", 166, 106);
            numTplThr = N(gCanvas, 212, 106, 50, 1, 255, 35, 0);
            lblTpl = L(gCanvas, "шаблона нет", 268, 106);

            L(gCanvas, "X", 10, 136); numX = N(gCanvas, 24, 136, 62, -100000, 100000, 0, 0);
            L(gCanvas, "Y", 92, 136); numY = N(gCanvas, 106, 136, 62, -100000, 100000, 0, 0);
            L(gCanvas, "W", 174, 136); numW = N(gCanvas, 192, 136, 62, 0, 100000, 0, 0);
            L(gCanvas, "H", 260, 136); numH = N(gCanvas, 276, 136, 62, 0, 100000, 0, 0);

            chkAutoFind = C(gCanvas, "Искать объект перед каждым рисованием", 10, 164, 360, false);
            Label hint = L(gCanvas, "«Выделить»: тяните мышью, Shift — квадрат. Выделение\nсохраняется как шаблон для поиска «По шаблону».", 10, 186);
            hint.ForeColor = Color.Gray;

            // --- Превью
            pic = new PictureBox();
            pic.Location = new Point(8, 358); pic.Size = new Size(390, 250);
            pic.BorderStyle = BorderStyle.FixedSingle;
            pic.Paint += Pic_Paint;
            Controls.Add(pic);
            lblInfo = new Label(); lblInfo.Location = new Point(8, 612); lblInfo.Size = new Size(390, 40);
            Controls.Add(lblInfo);

            // --- Рисование
            GroupBox gDraw = G("Рисование", 406, 6, 362, 502);
            chkTick = C(gDraw, "Тикрейт:", 10, 20, 75, false);
            cmbTickPreset = Cmb(gDraw, 88, 20, 128, new string[] { "Dota 2 (30 тиков)", "Монитор", "Вручную" });
            numTickHz = N(gDraw, 220, 20, 60, 1, 1000, 30, 0);
            L(gDraw, "Гц", 284, 20);
            chkTick.CheckedChanged += delegate { UpdateButtons(); };
            cmbTickPreset.SelectedIndexChanged += delegate { if (!loading) { ApplyTickPreset(); UpdateButtons(); RebuildPreview(); } };
            L(gDraw, "Шаг за тик, px:", 10, 46); numTickStep = N(gDraw, 110, 46, 55, 0.5m, 200, 6, 1);
            L(gDraw, "Запас, тиков:", 178, 46); numTickHold = N(gDraw, 270, 46, 55, 1, 20, 2, 1);
            L(gDraw, "Скорость, px/с:", 10, 72); numSpeed = N(gDraw, 220, 72, 90, 1, 100000, 600, 0);
            chkInstant = C(gDraw, "Очень быстро (5000 px/с)", 10, 98, 175, false);
            chkVertex = C(gDraw, "По вершинам (под тики)", 190, 98, 165, false);
            L(gDraw, "Пауза между штрихами, мс:", 10, 124); numPause = N(gDraw, 220, 124, 90, 0, 10000, 40, 0);
            L(gDraw, "Задержка нажатия/отпуск., мс:", 10, 150); numPress = N(gDraw, 220, 150, 90, 0, 2000, 35, 0);
            L(gDraw, "Остановка на углах, мс:", 10, 176); numCorner = N(gDraw, 220, 176, 90, 0, 2000, 25, 0);
            L(gDraw, "Отступ от краёв холста, %:", 10, 202); numMargin = N(gDraw, 220, 202, 90, 0, 45, 8, 0);
            L(gDraw, "Точность кривых, px:", 10, 228); numFlat = N(gDraw, 220, 228, 90, 0.05m, 20, 0.5m, 2);
            chkOutline = C(gDraw, "Контур букв", 10, 254, 105, true);
            chkContinuous = C(gDraw, "Буква одной линией (с возвратом)", 118, 254, 240, true);
            chkFill = C(gDraw, "Штриховка, шаг px:", 10, 280, 200, false);
            numFillStep = N(gDraw, 220, 280, 90, 0.5m, 500, 4, 1);
            L(gDraw, "Клавиша:", 10, 308);
            cmbMod = Cmb(gDraw, 70, 308, 75, new string[] { "Нет", "Alt", "Ctrl", "Shift" });
            cmbMod.SelectedIndex = 2;
            L(gDraw, "Кнопка мыши:", 150, 308);
            cmbButton = Cmb(gDraw, 240, 308, 110, new string[] { "Правая", "Левая" });
            L(gDraw, "Отпускать клавишу:", 10, 336);
            cmbRelease = Cmb(gDraw, 220, 336, 130, new string[] { "После буквы", "После штриха", "В конце текста" });
            cmbRelease.SelectedIndex = 2;
            L(gDraw, "Пауза после нажатия клавиши, мс:", 10, 364); numKeyMs = N(gDraw, 220, 364, 90, 0, 2000, 60, 0);
            L(gDraw, "Движение мыши:", 10, 392);
            cmbMove = Cmb(gDraw, 220, 392, 130, new string[] { "SendInput", "SetCursorPos" });
            chkBlock = C(gDraw, "Блокировать мышь пользователя во время рисования", 10, 418, 345, true);
            chkMin = C(gDraw, "Сворачивать это окно при рисовании", 10, 442, 345, true);
            L(gDraw, "Задержка перед стартом, с:", 10, 468); numDelay = N(gDraw, 220, 468, 90, 0, 60, 2, 1);

            btnDraw = B(this, "▶  Рисовать  (F9)", 406, 514, 176, BtnDraw_Click);
            btnDraw.Height = 38; btnDraw.Font = new Font("Segoe UI", 10f, FontStyle.Bold);
            btnStop = B(this, "■  Стоп  (Esc)", 592, 514, 176, delegate { if (drawer != null) drawer.Abort = true; });
            btnStop.Height = 38; btnStop.Font = new Font("Segoe UI", 10f, FontStyle.Bold);

            lblStatus = new Label();
            lblStatus.Location = new Point(406, 558); lblStatus.Size = new Size(362, 64);
            lblStatus.BorderStyle = BorderStyle.FixedSingle; lblStatus.Padding = new Padding(4);
            lblStatus.Text = "Готов.";
            Controls.Add(lblStatus);
            Label help = new Label();
            help.Location = new Point(406, 626); help.Size = new Size(362, 64); help.ForeColor = Color.DimGray;
            help.Text = "F9 — начать (из любого окна), Esc — прервать.\n" +
                        "Недорисовывает буквы — снизьте скорость, увеличьте\nостановку на углах и паузу после нажатия клавиши.";
            Controls.Add(help);

            rebuildTimer = new System.Windows.Forms.Timer(); rebuildTimer.Interval = 150;
            rebuildTimer.Tick += delegate { rebuildTimer.Stop(); RebuildPreview(); };
            pickTimer = new System.Windows.Forms.Timer(); pickTimer.Interval = 1000;
            pickTimer.Tick += PickTimer_Tick;

            ResumeLayout(false);

            LoadSettings();

            EventHandler changed = delegate { if (!loading) { rebuildTimer.Stop(); rebuildTimer.Start(); } };
            txt.TextChanged += changed;
            foreach (NumericUpDown n in new NumericUpDown[] { numX, numY, numW, numH, numMargin, numFlat, numFillStep, numSpeed, numPause, numPress, numCorner, numKeyMs, numTickHz, numTickStep, numTickHold })
                n.ValueChanged += changed;
            foreach (CheckBox c in new CheckBox[] { chkVertex, chkTick, chkContinuous, chkOutline, chkFill, chkInstant })
                c.CheckedChanged += changed;

            UpdateButtons();
            RebuildPreview();
        }

        // ---------- конструирование UI
        GroupBox G(string t, int x, int y, int w, int h)
        {
            GroupBox g = new GroupBox(); g.Text = t; g.Location = new Point(x, y); g.Size = new Size(w, h);
            Controls.Add(g); return g;
        }
        Label L(Control p, string t, int x, int y)
        {
            Label l = new Label(); l.Text = t; l.AutoSize = true; l.Location = new Point(x, y + 3);
            p.Controls.Add(l); return l;
        }
        Button B(Control p, string t, int x, int y, int w, EventHandler h)
        {
            Button b = new Button(); b.Text = t; b.Location = new Point(x, y); b.Size = new Size(w, 26);
            b.Click += h; p.Controls.Add(b); return b;
        }
        CheckBox C(Control p, string t, int x, int y, int w, bool v)
        {
            CheckBox c = new CheckBox(); c.Text = t; c.Location = new Point(x, y); c.Size = new Size(w, 22); c.Checked = v;
            p.Controls.Add(c); return c;
        }
        NumericUpDown N(Control p, int x, int y, int w, decimal min, decimal max, decimal val, int dec)
        {
            NumericUpDown n = new NumericUpDown(); n.Location = new Point(x, y); n.Width = w;
            n.Minimum = min; n.Maximum = max; n.DecimalPlaces = dec; n.Value = val;
            n.Increment = dec > 0 ? 0.1m : 1m;
            p.Controls.Add(n); return n;
        }
        ComboBox Cmb(Control p, int x, int y, int w, string[] items)
        {
            ComboBox c = new ComboBox(); c.DropDownStyle = ComboBoxStyle.DropDownList;
            c.Location = new Point(x, y); c.Width = w; c.Items.AddRange(items); c.SelectedIndex = 0;
            p.Controls.Add(c); return c;
        }

        // ---------- хоткей F9
        protected override void OnHandleCreated(EventArgs e)
        {
            base.OnHandleCreated(e);
            if (!Native.RegisterHotKey(Handle, 1, 0x4000 /*MOD_NOREPEAT*/, (uint)Keys.F9))
                SetStatusDirect("Не удалось зарегистрировать F9 (занят другой программой). Используйте кнопку.");
        }

        protected override void WndProc(ref Message m)
        {
            if (m.Msg == 0x0312 && m.WParam.ToInt32() == 1) { StartDrawing(); return; }
            base.WndProc(ref m);
        }

        protected override void OnFormClosing(FormClosingEventArgs e)
        {
            if (drawer != null) drawer.Abort = true;
            try { Native.UnregisterHotKey(Handle, 1); } catch { }
            SaveSettings();
            base.OnFormClosing(e);
        }

        // ---------- статус
        void UI(Action a)
        {
            if (IsDisposed || !IsHandleCreated) return;
            try { BeginInvoke(a); } catch { }
        }
        void SetStatus(string s) { UI(delegate { lblStatus.Text = s; }); }
        void SetStatusDirect(string s) { lblStatus.Text = s; }

        void UpdateButtons()
        {
            btnDraw.Enabled = !busy;
            btnStop.Enabled = busy;
            btnFind.Enabled = !busy;
            btnSelect.Enabled = !busy;
            bool sys = cmbFontKind.SelectedIndex == 1;
            btnFont.Enabled = sys;
            chkOutline.Enabled = sys;
            chkContinuous.Enabled = !sys;
            numSpeed.Enabled = !chkTick.Checked; chkInstant.Enabled = !chkTick.Checked;
            chkVertex.Enabled = chkTick.Checked;
            numTickStep.Enabled = numTickHold.Enabled = cmbTickPreset.Enabled = chkTick.Checked;
            numTickHz.Enabled = chkTick.Checked && cmbTickPreset.SelectedIndex == 2; chkFill.Enabled = sys; numFillStep.Enabled = sys;
            lblFont.Text = sys ? fontFamily + (fontStyle != FontStyle.Regular ? ", " + fontStyle : "") : "";
            pnlColor.BackColor = targetColor;
            lblTpl.Text = template != null ? template.Width + "×" + template.Height : "шаблона нет";
        }

        Rectangle CurRect()
        {
            return new Rectangle((int)numX.Value, (int)numY.Value, (int)numW.Value, (int)numH.Value);
        }

        void SetRect(Rectangle r)
        {
            numX.Value = Clamp(numX, r.X); numY.Value = Clamp(numY, r.Y);
            numW.Value = Clamp(numW, r.Width); numH.Value = Clamp(numH, r.Height);
        }
        static decimal Clamp(NumericUpDown n, decimal v) { return Math.Max(n.Minimum, Math.Min(n.Maximum, v)); }

        Point CanvasCenter()
        {
            Rectangle r = CurRect();
            return (r.Width >= 2 && r.Height >= 2) ? new Point(r.X + r.Width / 2, r.Y + r.Height / 2) : Cursor.Position;
        }

        // Пресет тикрейта: Dota 2 — фиксированные 30 тиков сервера; «Монитор» — частота монитора с холстом.
        void ApplyTickPreset()
        {
            decimal hz;
            if (cmbTickPreset.SelectedIndex == 0) hz = 30;
            else if (cmbTickPreset.SelectedIndex == 1) hz = Native.MonitorHz(CanvasCenter());
            else return;
            hz = Clamp(numTickHz, hz);
            if (numTickHz.Value != hz) numTickHz.Value = hz;
        }

        // ---------- превью
        void RebuildPreview()
        {
            Rectangle r = CurRect();
            RectangleF target = (r.Width >= 2 && r.Height >= 2) ? (RectangleF)r : new RectangleF(0, 0, 400, 400);
            try
            {
                previewStrokes = VectorText.BuildAny(cmbFontKind.SelectedIndex, txt.Text, fontFamily, fontStyle, target,
                    (float)numMargin.Value, (float)numFlat.Value, chkOutline.Checked, chkFill.Checked, (float)numFillStep.Value, chkContinuous.Checked);
            }
            catch (Exception ex)
            {
                previewStrokes = new List<Stroke>();
                lblInfo.Text = "Ошибка построения: " + ex.Message;
                pic.Invalidate();
                return;
            }
            int pts = 0; double len = 0;
            foreach (Stroke s in previewStrokes)
            {
                pts += s.Pts.Count;
                for (int i = 1; i < s.Pts.Count; i++)
                {
                    double dx = s.Pts[i].X - s.Pts[i - 1].X, dy = s.Pts[i].Y - s.Pts[i - 1].Y;
                    len += Math.Sqrt(dx * dx + dy * dy);
                }
            }
            DrawSettings ds = MakeDrawSettings();
            double t = Drawer.EstimateSeconds(previewStrokes, ds);
            int monHz = Native.MonitorHz(CanvasCenter());
            string tick = chkTick.Checked
                ? string.Format("\nТикрейт {0} Гц: скорость {1:0} px/с, задержки ≥ {2} мс.  Монитор: {3} Гц",
                    numTickHz.Value, ds.Speed, (int)Math.Ceiling(1000.0 / (double)numTickHz.Value * (double)numTickHold.Value), monHz)
                : "\nМонитор: " + monHz + " Гц";
            if (ds.VertexMode)
            {
                int verts = 0;
                foreach (Stroke st in previewStrokes) verts += Drawer.Simplify(st.Pts, ds.VertexEps).Count;
                tick = string.Format("\nПо вершинам: {0} вершин × {1:0} мс, нажатия ≥ {2} мс.  Монитор: {3} Гц",
                    verts, Math.Ceiling(ds.VertexHoldMs), ds.PressMs, monHz);
            }
            string size = "";
            if (VectorText.LastLetterPx > 0)
                size = string.Format(",  буквы {0:0} px{1}", VectorText.LastLetterPx,
                    VectorText.LastLetterPx < 28 ? " — МЕЛКО, уменьшите отступ или текст" : "");
            lblInfo.Text = string.Format("Штрихов: {0},  ≈ {1:0.0} с{2}{3}{4}",
                previewStrokes.Count, t, size, (r.Width < 2 || r.Height < 2) ? "  (холст не задан)" : "", tick);
            if (cmbFontKind.SelectedIndex == 6)
                lblInfo.Text = "Внешний круг рисуется за 0,5 с, внутренний — за 0,25 с.\n" +
                    "Частота точек = углы внешнего × 2 = углы внутреннего × 4 (30/с → ≈15 и ≈8 углов, ±1).";
            pic.Invalidate();
        }

        void Pic_Paint(object sender, PaintEventArgs e)
        {
            Graphics g = e.Graphics;
            g.Clear(Color.FromArgb(40, 40, 48));
            g.SmoothingMode = SmoothingMode.AntiAlias;
            Rectangle r0 = CurRect();
            RectangleF R = (r0.Width >= 2 && r0.Height >= 2) ? (RectangleF)r0 : new RectangleF(0, 0, 400, 400);
            float pw = pic.ClientSize.Width - 16, ph = pic.ClientSize.Height - 16;
            float sc = Math.Min(pw / R.Width, ph / R.Height);
            float ox = (pic.ClientSize.Width - R.Width * sc) / 2f, oy = (pic.ClientSize.Height - R.Height * sc) / 2f;
            using (SolidBrush cb = new SolidBrush(Color.FromArgb(225, 218, 196)))
                g.FillRectangle(cb, ox, oy, R.Width * sc, R.Height * sc);
            using (Pen pen = new Pen(Color.FromArgb(20, 20, 30), 1.3f))
            using (Pen first = new Pen(Color.FromArgb(200, 40, 40), 1.3f))
            {
                for (int i = 0; i < previewStrokes.Count; i++)
                {
                    List<PointF> p = previewStrokes[i].Pts;
                    if (p.Count < 2) continue;
                    PointF[] a = new PointF[p.Count];
                    for (int k = 0; k < p.Count; k++) a[k] = new PointF(ox + (p[k].X - R.X) * sc, oy + (p[k].Y - R.Y) * sc);
                    g.DrawLines(i == 0 ? first : pen, a);
                }
            }
        }

        // ---------- обработчики
        void BtnFont_Click(object sender, EventArgs e)
        {
            using (FontDialog d = new FontDialog())
            {
                try { d.Font = new Font(fontFamily, 20f, fontStyle); } catch { }
                d.ShowEffects = false;
                if (d.ShowDialog(this) == DialogResult.OK)
                {
                    fontFamily = d.Font.FontFamily.Name;
                    fontStyle = d.Font.Style & (FontStyle.Bold | FontStyle.Italic);
                    UpdateButtons();
                    RebuildPreview();
                }
            }
        }

        void PnlColor_Click(object sender, EventArgs e)
        {
            using (ColorDialog d = new ColorDialog())
            {
                d.Color = targetColor; d.FullOpen = true;
                if (d.ShowDialog(this) == DialogResult.OK) { targetColor = d.Color; UpdateButtons(); }
            }
        }

        void BtnPick_Click(object sender, EventArgs e)
        {
            pickLeft = 3;
            btnPick.Enabled = false;
            SetStatusDirect("Наведите курсор на цвет холста... 3");
            pickTimer.Start();
        }

        void PickTimer_Tick(object sender, EventArgs e)
        {
            pickLeft--;
            if (pickLeft > 0) { SetStatusDirect("Наведите курсор на цвет холста... " + pickLeft); return; }
            pickTimer.Stop();
            btnPick.Enabled = true;
            Point p = Cursor.Position;
            targetColor = Detector.PixelAt(p);
            UpdateButtons();
            SetStatusDirect(string.Format("Цвет взят в ({0},{1}): R{2} G{3} B{4}", p.X, p.Y, targetColor.R, targetColor.G, targetColor.B));
            cmbMethod.SelectedIndex = 1;
        }

        void BtnTpl_Click(object sender, EventArgs e)
        {
            using (OpenFileDialog d = new OpenFileDialog())
            {
                d.Filter = "Изображения|*.png;*.bmp;*.jpg;*.jpeg|Все файлы|*.*";
                if (d.ShowDialog(this) != DialogResult.OK) return;
                try
                {
                    Bitmap nb;
                    using (Bitmap tmp = new Bitmap(d.FileName)) nb = new Bitmap(tmp);
                    SetTemplate(nb, true);
                    cmbMethod.SelectedIndex = 2;
                    SetStatusDirect("Шаблон загружен: " + Path.GetFileName(d.FileName));
                }
                catch (Exception ex) { SetStatusDirect("Не удалось загрузить: " + ex.Message); }
            }
        }

        void SetTemplate(Bitmap b, bool save)
        {
            if (template != null) template.Dispose();
            template = b;
            if (save) { try { template.Save(TplPath, ImageFormat.Png); } catch { } }
            UpdateButtons();
        }

        void BtnSelect_Click(object sender, EventArgs e)
        {
            Hide();
            Thread.Sleep(250);
            Rectangle vs;
            Bitmap shot = Detector.Capture(out vs);
            try
            {
                using (SelectForm f = new SelectForm(shot, vs))
                {
                    if (f.ShowDialog() == DialogResult.OK)
                    {
                        SetRect(f.Result);
                        SetTemplate(shot.Clone(f.LocalSel, PixelFormat.Format32bppArgb), true);
                        SetStatusDirect(string.Format("Холст: {0},{1}  {2}×{3}. Сохранён как шаблон.", f.Result.X, f.Result.Y, f.Result.Width, f.Result.Height));
                    }
                }
            }
            finally
            {
                shot.Dispose();
                Show();
                Activate();
            }
        }

        DetectParams MakeDetectParams()
        {
            DetectParams p = new DetectParams();
            p.Color = targetColor;
            p.Tol = (int)numTol.Value;
            p.Square = chkSquare.Checked;
            p.Template = template != null ? new Bitmap(template) : null;
            p.TplThr = (int)numTplThr.Value;
            return p;
        }

        void BtnFind_Click(object sender, EventArgs e)
        {
            int method = cmbMethod.SelectedIndex;
            if (method == 0) { SetStatusDirect("Метод «Вручную»: задайте X/Y/W/H или нажмите «Выделить...»."); return; }
            DetectParams p = MakeDetectParams();
            Hide();
            Thread.Sleep(250);
            Rectangle? r = null; string msg = "";
            Stopwatch sw = Stopwatch.StartNew();
            try { r = Detector.Detect(method, p, out msg); }
            catch (Exception ex) { msg = ex.Message; }
            finally { if (p.Template != null) p.Template.Dispose(); Show(); Activate(); }
            if (r.HasValue)
            {
                SetRect(r.Value);
                SetStatusDirect(string.Format("Найдено: {0},{1}  {2}×{3}  ({4}, {5} мс)", r.Value.X, r.Value.Y, r.Value.Width, r.Value.Height, msg, sw.ElapsedMilliseconds));
            }
            else SetStatusDirect("Не найдено: " + msg);
        }

        void BtnDraw_Click(object sender, EventArgs e) { StartDrawing(); }

        // Настройки рисования из окна. В режиме тикрейта: скорость = шаг за тик × тикрейт,
        // все задержки — не меньше «запаса» тиков, чтобы игра успела увидеть каждое нажатие и угол.
        DrawSettings MakeDrawSettings()
        {
            ApplyTickPreset();
            DrawSettings d = new DrawSettings();
            d.Speed = (double)numSpeed.Value;
            d.Instant = chkInstant.Checked;
            d.PauseMs = (int)numPause.Value;
            d.PressMs = (int)numPress.Value;
            d.CornerMs = (int)numCorner.Value;
            d.KeyMs = (int)numKeyMs.Value;
            d.UseSetCursorPos = cmbMove.SelectedIndex == 1;
            ushort[] mods = { 0, 0x12, 0x11, 0x10 };
            d.ModVk = mods[Math.Max(0, cmbMod.SelectedIndex)];
            d.KeyRelease = cmbRelease.SelectedIndex;
            d.RightButton = cmbButton.SelectedIndex == 0;
            if (chkTick.Checked)
            {
                double hz = (double)numTickHz.Value;
                int minMs = (int)Math.Ceiling(1000.0 / hz * (double)numTickHold.Value);
                d.Instant = false;
                d.TickHz = hz;
                d.TickMaxStep = (double)numTickStep.Value;
                d.TickTol = Math.Max(0.5, (double)numFlat.Value);
                d.Speed = d.TickMaxStep * hz;
                d.PauseMs = Math.Max(d.PauseMs, minMs);
                d.PressMs = Math.Max(d.PressMs, minMs);
                d.CornerMs = Math.Max(d.CornerMs, minMs);
                d.KeyMs = Math.Max(d.KeyMs, minMs);
                if (chkVertex.Checked)
                {
                    d.VertexMode = true;
                    d.VertexHoldMs = 1000.0 / hz * 1.3;
                    d.VertexEps = Math.Max(0.5, (double)numFlat.Value);
                }
            }
            return d;
        }

        // ---------- запуск рисования
        void StartDrawing()
        {
            if (busy) return;
            if (cmbFontKind.SelectedIndex < 2 && txt.Text.Trim().Length == 0) { SetStatusDirect("Введите текст."); return; }

            Job j = new Job();
            j.Text = txt.Text; j.Family = fontFamily; j.Style = fontStyle;
            j.FontKind = cmbFontKind.SelectedIndex;
            j.Continuous = chkContinuous.Checked;
            j.Margin = (float)numMargin.Value; j.Flat = (float)numFlat.Value;
            j.Outline = chkOutline.Checked; j.Fill = chkFill.Checked; j.FillStep = (float)numFillStep.Value;
            j.Method = cmbMethod.SelectedIndex;
            j.AutoFind = chkAutoFind.Checked;
            j.Block = chkBlock.Checked; j.Minimize = chkMin.Checked;
            j.Delay = (double)numDelay.Value;
            j.Rect = CurRect();
            j.Det = MakeDetectParams();
            j.Draw = MakeDrawSettings();

            busy = true;
            drawer = new Drawer();
            guard = new InputGuard();
            Drawer dr = drawer;
            guard.OnEsc = delegate { dr.Abort = true; };
            UpdateButtons();
            if (j.Minimize) WindowState = FormWindowState.Minimized;

            Thread th = new Thread(delegate () { JobThread(j); });
            th.IsBackground = true;
            th.Start();
        }

        void JobThread(Job j)
        {
            string result = "";
            try
            {
                guard.Start();
                Stopwatch cd = Stopwatch.StartNew();
                int shown = -1;
                while (cd.Elapsed.TotalSeconds < j.Delay && !drawer.Abort)
                {
                    int left = (int)Math.Ceiling(j.Delay - cd.Elapsed.TotalSeconds);
                    if (left != shown) { SetStatus("Старт через " + left + " с...  (Esc — отмена)"); shown = left; }
                    Thread.Sleep(20);
                }
                if (drawer.Abort) { result = "Отменено."; return; }

                Rectangle rect = j.Rect;
                if (j.AutoFind && j.Method != 0)
                {
                    SetStatus("Поиск объекта на экране...");
                    string msg;
                    Rectangle? r = Detector.Detect(j.Method, j.Det, out msg);
                    if (!r.HasValue) { result = "Объект не найден: " + msg; return; }
                    rect = r.Value;
                    UI(delegate { SetRect(rect); });
                }
                if (rect.Width < 2 || rect.Height < 2) { result = "Не задана область холста (W/H)."; return; }

                List<Stroke> strokes = VectorText.BuildAny(j.FontKind, j.Text, j.Family, j.Style, rect, j.Margin, j.Flat, j.Outline, j.Fill, j.FillStep, j.Continuous);
                if (strokes.Count == 0) { result = "Нечего рисовать."; return; }

                guard.BlockMouse = j.Block;
                Stopwatch sw = Stopwatch.StartNew();
                int lastReport = 0;
                bool ok = drawer.Run(strokes, j.Draw, delegate (int i, int n)
                {
                    int now = Environment.TickCount;
                    if (now - lastReport > 100 || i == n) { lastReport = now; SetStatus("Рисую: штрих " + i + " / " + n + "   (Esc — стоп)"); }
                });
                result = ok ? "Готово за " + sw.Elapsed.TotalSeconds.ToString("0.0") + " с (" + strokes.Count + " штрихов)." : "Прервано (Esc).";
            }
            catch (Exception ex) { result = "Ошибка: " + ex.Message; }
            finally
            {
                guard.Stop();
                if (j.Det.Template != null) j.Det.Template.Dispose();
                string res = result;
                UI(delegate
                {
                    busy = false;
                    UpdateButtons();
                    if (j.Minimize) { WindowState = FormWindowState.Normal; Activate(); }
                    SetStatusDirect(res);
                });
            }
        }

        // ---------- настройки
        static string Esc(string s) { return s.Replace("\\", "\\\\").Replace("\r", "").Replace("\n", "\\n"); }
        static string Unesc(string s)
        {
            StringBuilder b = new StringBuilder();
            for (int i = 0; i < s.Length; i++)
            {
                if (s[i] == '\\' && i + 1 < s.Length) { i++; b.Append(s[i] == 'n' ? "\r\n" : s[i].ToString()); }
                else b.Append(s[i]);
            }
            return b.ToString();
        }

        void SaveSettings()
        {
            CultureInfo ci = CultureInfo.InvariantCulture;
            StringBuilder sb = new StringBuilder();
            Action<string, object> w = delegate (string k, object v) { sb.Append(k).Append('=').Append(Convert.ToString(v, ci)).Append("\r\n"); };
            w("text", Esc(txt.Text));
            w("font", fontFamily); w("style", (int)fontStyle);
            w("fontkind", cmbFontKind.SelectedIndex);
            w("method", cmbMethod.SelectedIndex);
            w("color", targetColor.ToArgb()); w("tol", numTol.Value); w("square", chkSquare.Checked);
            w("tplthr", numTplThr.Value);
            w("x", numX.Value); w("y", numY.Value); w("w", numW.Value); w("h", numH.Value);
            w("autofind", chkAutoFind.Checked);
            w("speed", numSpeed.Value); w("tick", chkTick.Checked); w("vertex", chkVertex.Checked); w("tickpreset", cmbTickPreset.SelectedIndex); w("tickhz", numTickHz.Value); w("tickstep", numTickStep.Value); w("tickhold", numTickHold.Value); w("instant", chkInstant.Checked);
            w("pause", numPause.Value); w("pressms", numPress.Value); w("corner", numCorner.Value); w("margin", numMargin.Value);
            w("flat", numFlat.Value); w("outline", chkOutline.Checked); w("continuous", chkContinuous.Checked); w("fill", chkFill.Checked); w("fillstep", numFillStep.Value);
            w("mod", cmbMod.SelectedIndex); w("keyrelease", cmbRelease.SelectedIndex); w("button", cmbButton.SelectedIndex); w("keyms", numKeyMs.Value); w("move", cmbMove.SelectedIndex);
            w("block", chkBlock.Checked); w("min", chkMin.Checked); w("delay", numDelay.Value);
            try { File.WriteAllText(IniPath, sb.ToString(), Encoding.UTF8); } catch { }
        }

        void LoadSettings()
        {
            loading = true;
            try
            {
                if (File.Exists(TplPath))
                {
                    try { Bitmap nb; using (Bitmap tmp = new Bitmap(TplPath)) nb = new Bitmap(tmp); SetTemplate(nb, false); } catch { }
                }
                if (!File.Exists(IniPath)) return;
                Dictionary<string, string> d = new Dictionary<string, string>();
                foreach (string line in File.ReadAllLines(IniPath, Encoding.UTF8))
                {
                    int i = line.IndexOf('=');
                    if (i > 0) d[line.Substring(0, i)] = line.Substring(i + 1);
                }
                CultureInfo ci = CultureInfo.InvariantCulture;
                string v;
                if (d.TryGetValue("text", out v)) txt.Text = Unesc(v);
                if (d.TryGetValue("font", out v) && v.Length > 0)
                {
                    try { using (FontFamily ff = new FontFamily(v)) fontFamily = v; } catch { }
                }
                if (d.TryGetValue("style", out v)) fontStyle = (FontStyle)int.Parse(v, ci);
                if (d.TryGetValue("color", out v)) targetColor = Color.FromArgb(int.Parse(v, ci));
                Action<string, ComboBox> cb = delegate (string k, ComboBox c)
                {
                    string s; int n;
                    if (d.TryGetValue(k, out s) && int.TryParse(s, NumberStyles.Integer, ci, out n) && n >= 0 && n < c.Items.Count) c.SelectedIndex = n;
                };
                Action<string, NumericUpDown> nu = delegate (string k, NumericUpDown c)
                {
                    string s; decimal n;
                    if (d.TryGetValue(k, out s) && decimal.TryParse(s, NumberStyles.Number, ci, out n)) c.Value = Clamp(c, n);
                };
                Action<string, CheckBox> ch = delegate (string k, CheckBox c)
                {
                    string s; bool b;
                    if (d.TryGetValue(k, out s) && bool.TryParse(s, out b)) c.Checked = b;
                };
                cb("fontkind", cmbFontKind); cb("method", cmbMethod); cb("mod", cmbMod); cb("keyrelease", cmbRelease); cb("button", cmbButton); cb("move", cmbMove);
                nu("tol", numTol); nu("tplthr", numTplThr);
                nu("x", numX); nu("y", numY); nu("w", numW); nu("h", numH);
                nu("speed", numSpeed); nu("tickhz", numTickHz); nu("tickstep", numTickStep); nu("tickhold", numTickHold); ch("tick", chkTick); ch("vertex", chkVertex); cb("tickpreset", cmbTickPreset); nu("pause", numPause); nu("pressms", numPress); nu("corner", numCorner); nu("keyms", numKeyMs); nu("margin", numMargin);
                nu("flat", numFlat); nu("fillstep", numFillStep); nu("delay", numDelay);
                ch("square", chkSquare); ch("autofind", chkAutoFind); ch("instant", chkInstant);
                ch("outline", chkOutline); ch("continuous", chkContinuous); ch("fill", chkFill); ch("block", chkBlock); ch("min", chkMin);
            }
            catch { }
            finally { loading = false; }
        }
    }
}
