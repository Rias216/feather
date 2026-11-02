using System;
using System.Drawing;
using System.Windows.Forms;

sealed class AuditApp : Form {
    public Action Handoff;
    readonly TextBox editor = new TextBox();
    readonly Label status = new Label();
    readonly CheckBox protect = new CheckBox();
    protected override void WndProc(ref Message message) {
        if (message.Msg == 0x020e) {
            status.Text = "Horizontal wheel: " + (short)(message.WParam.ToInt64() >> 16);
            return;
        }
        base.WndProc(ref message);
    }
    public AuditApp(string title) {
        Text = title; Name = "AuditApp"; ClientSize = new Size(560, 360);
        StartPosition = FormStartPosition.Manual; Location = new Point(100, 100);
        editor.Name = "editor"; editor.AccessibleName = "Audit text";
        editor.SetBounds(20, 20, 500, 90); editor.Multiline = true;
        var apply = new Button { Name = "apply", Text = "Apply" };
        apply.SetBounds(20, 130, 100, 32);
        apply.Click += (s, e) => status.Text = "Applied: " + editor.Text;
        var modal = new Button { Name = "modal", Text = "Open dialog" };
        modal.SetBounds(140, 130, 120, 32);
        modal.Click += (s, e) => MessageBox.Show(this, "Audit modal body", "Audit dialog", MessageBoxButtons.OK);
        protect.Name = "protect"; protect.Text = "Protect close"; protect.SetBounds(280, 130, 150, 32);
        status.Name = "status"; status.Text = "Ready"; status.SetBounds(20, 190, 500, 40);
        var hiddenModal = new Button { Name = "hiddenModal", Text = "Hidden owner dialog" };
        hiddenModal.SetBounds(20, 245, 180, 32);
        hiddenModal.Click += (s, e) => { Hide(); MessageBox.Show(this, "Hidden owner body", "Hidden owner dialog", MessageBoxButtons.OKCancel); Show(); };
        var handoff = new Button { Name = "handoff", Text = "Replace window" };
        handoff.SetBounds(210, 245, 110, 32);
        handoff.Click += (s, e) => { if (Handoff != null) Handoff(); };
        var duplicate = new Button { Name = "duplicateOne", Text = "Duplicate" };
        duplicate.SetBounds(330, 245, 100, 32);
        duplicate.Click += (s, e) => status.Text = "Duplicate invoked";
        var disabled = new Button { Name = "duplicateTwo", Text = "Duplicate", Enabled = false };
        disabled.SetBounds(440, 245, 100, 32);
        var readOnly = new TextBox { Name = "readonly", Text = "fixed", ReadOnly = true, Multiline = true };
        readOnly.SetBounds(20, 290, 500, 40);
        var canvas = new Panel { Name = "canvas", BackColor = Color.White };
        canvas.SetBounds(440, 130, 100, 46);
        canvas.MouseUp += (s, e) => status.Text = "Stroke: " + e.X + "," + e.Y;
        Controls.AddRange(new Control[] { editor, apply, modal, protect, status, readOnly, hiddenModal, handoff, duplicate, disabled, canvas });
        FormClosing += (s, e) => {
            if (protect.Checked && MessageBox.Show(this, "Discard audit edits?", "Unsaved audit", MessageBoxButtons.OKCancel) != DialogResult.OK) e.Cancel = true;
        };
    }
    [STAThread] static void Main(string[] args) {
        Application.EnableVisualStyles();
        Application.SetCompatibleTextRenderingDefault(false);
        Application.Run(new AuditContext(args.Length == 0 ? "App Lab audit" : args[0]));
    }
}

sealed class AuditContext : ApplicationContext {
    public AuditContext(string title) { Replace(title); }
    void Replace(string title) {
        var previous = MainForm;
        var next = new AuditApp(title);
        next.Handoff = () => Replace("Replacement audit");
        MainForm = next;
        next.Show();
        if (previous != null) previous.Close();
    }
}
