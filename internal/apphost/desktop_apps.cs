using System;
using System.Collections.Generic;
using System.Drawing;
using System.IO;
using System.Runtime.InteropServices;
using System.Text;
using System.Web.Script.Serialization;
using System.Windows.Forms;

sealed class DesktopLaunchEntry {
    public string Name,Path;
    public string[] Args;
}

// Ordinary buttons keep menu actions accessible on a non-input desktop;
// native menu providers can register host hotkeys while invoking an item.
sealed class DesktopPopup : Form {
    readonly FlowLayoutPanel entries=new FlowLayoutPanel();
    public DesktopPopup(string name) {
        Name=name;Text="Desktop menu";FormBorderStyle=FormBorderStyle.None;ShowInTaskbar=false;
        StartPosition=FormStartPosition.Manual;Font=new Font("Segoe UI",9f);ClientSize=new Size(210,8);Padding=new Padding(4);
        entries.Dock=DockStyle.Fill;entries.FlowDirection=FlowDirection.TopDown;entries.WrapContents=false;entries.Margin=Padding.Empty;
        Controls.Add(entries);KeyPreview=true;
        KeyDown+=(s,e)=>{
            if(e.KeyCode==Keys.Escape) {Hide();e.SuppressKeyPress=true;}
            if(e.KeyCode==Keys.Down || e.KeyCode==Keys.Up) {entries.SelectNextControl(entries.ContainsFocus?ActiveControl:null,e.KeyCode==Keys.Down,true,true,true);e.SuppressKeyPress=true;}
        };
        DesktopBridge.Theme(this);
    }
    internal void Add(string text,Action action) {
        var button=DesktopBridge.Button("menu"+text.Replace(" ",""),text,(s,e)=>{Hide();action();});
        button.AutoSize=false;button.SetBounds(0,0,202,31);button.Margin=Padding.Empty;button.TextAlign=ContentAlignment.MiddleLeft;button.Padding=new Padding(9,0,0,0);button.FlatAppearance.BorderSize=0;
        entries.Controls.Add(button);ClientSize=new Size(210,entries.Controls.Count*31+8);DesktopBridge.Theme(this);
    }
    internal void ShowAt(Form owner,Point location) {Location=location;Show(owner);if(entries.Controls.Count>0) entries.Controls[0].Focus();}
    protected override void OnPaint(PaintEventArgs e) {using(var edge=new Pen(Color.FromArgb(70,DesktopPaint.Muted))) e.Graphics.DrawRectangle(edge,0,0,Width-1,Height-1);base.OnPaint(e);}
    protected override void Dispose(bool disposing) {if(disposing) Font.Dispose();base.Dispose(disposing);}
}

static class DesktopBridge {
    internal const long Tag=0x46454154;
    [StructLayout(LayoutKind.Sequential)] internal struct CopyPacket { public IntPtr Tag;public uint Size;public IntPtr Data; }
    [DllImport("user32.dll")] static extern bool EnumWindows(EnumWindow visit,IntPtr state);
    delegate bool EnumWindow(IntPtr window,IntPtr state);
    [DllImport("user32.dll",CharSet=CharSet.Unicode)] static extern IntPtr GetProp(IntPtr window,string name);
    [DllImport("user32.dll")] static extern IntPtr SendMessageTimeout(IntPtr window,uint message,IntPtr w,ref CopyPacket data,uint flags,uint timeout,out UIntPtr result);
    internal static void Request(Form sender,string action,string path,string[] args) {
        IntPtr shell=IntPtr.Zero;
        EnumWindows((window,state)=>{ if(GetProp(window,"Feather.Shell")!=IntPtr.Zero) { shell=window;return false; }return true; },IntPtr.Zero);
        if(shell==IntPtr.Zero) throw new InvalidOperationException("The desktop is no longer available.");
        string text=new JavaScriptSerializer().Serialize(new {action=action,path=path,args=args??new string[0]});
        var data=new CopyPacket {Tag=new IntPtr(Tag),Size=(uint)((text.Length+1)*2),Data=Marshal.StringToHGlobalUni(text)};
        try {
            UIntPtr result;
            if(SendMessageTimeout(shell,0x004a,sender.Handle,ref data,2,1500,out result)==IntPtr.Zero || result.ToUInt64()!=1)
                throw new InvalidOperationException("The desktop could not open the application. Check Start before trying again.");
        } finally { Marshal.FreeHGlobal(data.Data); }
    }
    internal static Button Button(string name,string text,EventHandler click) {
        var button=new Button {Name=name,Text=text,AutoSize=true,Height=30,FlatStyle=FlatStyle.Flat,Margin=new Padding(4)};
        button.FlatAppearance.BorderColor=Color.FromArgb(65,DesktopPaint.Muted);button.Click+=click;return button;
    }
    internal static void Theme(Control control) {
        control.BackColor=DesktopPaint.Surface;control.ForeColor=DesktopPaint.Text;
        foreach(Control child in control.Controls) Theme(child);
        if(control is TextBox || control is ListView) control.BackColor=DesktopPaint.Background;
    }
}

sealed class DesktopLauncher : Form {
    readonly TextBox search=new TextBox();
    readonly FlowLayoutPanel entries=new FlowLayoutPanel();
    readonly Label status=new Label();
    readonly Button run,browse;
    readonly List<DesktopLaunchEntry> apps=new List<DesktopLaunchEntry>();
    readonly Action<string,string,string[]> launch;
    public DesktopLauncher(Action<string,string,string[]> launch) {
        this.launch=launch;
        Name="DesktopLauncher";Text="Start";FormBorderStyle=FormBorderStyle.None;ShowInTaskbar=false;ControlBox=false;
        StartPosition=FormStartPosition.Manual;Font=new Font("Segoe UI",10f);KeyPreview=true;
        Padding=new Padding(16);Size=new Size(400,470);
        var title=new Label {Text="Apps & files",UseMnemonic=false,AutoSize=false,Dock=DockStyle.Top,Height=35,Font=new Font("Segoe UI",13f,FontStyle.Bold)};
        search.Name="launcherSearch";search.AccessibleName="Search apps or enter an executable path";search.Dock=DockStyle.Top;
        search.TextChanged+=(s,e)=>RenderEntries();
        search.KeyDown+=(s,e)=>{
            if(e.KeyCode==Keys.Enter) {
                e.SuppressKeyPress=true;
                string path=search.Text.Trim().Trim('"');
                if(File.Exists(path) && string.Equals(System.IO.Path.GetExtension(path),".exe",StringComparison.OrdinalIgnoreCase)) launch("launch",path,null);
                else foreach(Control control in entries.Controls) { var button=control as Button;if(button!=null && button.Enabled) { button.PerformClick();break; } }
            }
            if(e.KeyCode==Keys.Down && entries.Controls.Count>0) { entries.Controls[0].Focus();e.SuppressKeyPress=true; }
        };
        entries.Name="launcherApps";entries.Dock=DockStyle.Fill;entries.FlowDirection=FlowDirection.TopDown;entries.WrapContents=false;entries.AutoScroll=true;entries.Padding=new Padding(0,8,0,0);
        entries.SizeChanged+=(s,e)=>{foreach(Control c in entries.Controls) c.Width=Math.Max(80,entries.ClientSize.Width-24);};
        var bottom=new FlowLayoutPanel {Dock=DockStyle.Bottom,Height=44,FlowDirection=FlowDirection.LeftToRight,WrapContents=false};
        run=DesktopBridge.Button("runApplication","Run path",(s,e)=>{
            string path=search.Text.Trim().Trim('"');
            if(path.Length==0) { SetStatus("Enter an executable path above, or choose Browse.",false);search.Focus();return; }
            launch("launch",path,null);
        });
        browse=DesktopBridge.Button("browseApplication","Browse…",(s,e)=>{
            using(var dialog=new OpenFileDialog {Title="Open application",Filter="Windows applications (*.exe)|*.exe",CheckFileExists=true})
                if(dialog.ShowDialog(this)==DialogResult.OK) launch("launch",dialog.FileName,null);
        });
        bottom.Controls.Add(run);bottom.Controls.Add(browse);
        status.Name="launcherStatus";status.AccessibleName="Launch status";status.Dock=DockStyle.Bottom;status.Height=58;status.AutoEllipsis=true;status.Padding=new Padding(0,5,0,0);
        Controls.Add(entries);Controls.Add(status);Controls.Add(bottom);Controls.Add(search);Controls.Add(title);
        KeyDown+=(s,e)=>{if(e.KeyCode==Keys.Escape) {Hide();e.SuppressKeyPress=true;}};
        RenderEntries();ApplyTheme();
    }
    internal void ApplyTheme() { DesktopBridge.Theme(this); }
    internal void SetApps(IEnumerable<DesktopLaunchEntry> values) { apps.Clear();apps.AddRange(values);RenderEntries(); }
    internal void SetStatus(string text,bool busy) { status.Text=text;entries.Enabled=search.Enabled=run.Enabled=browse.Enabled=!busy; }
    internal void SelectSearch(bool runPath) { search.Focus();search.SelectAll(); }
    void RenderEntries() {
        entries.SuspendLayout();
        while(entries.Controls.Count>0) {var control=entries.Controls[0];entries.Controls.RemoveAt(0);control.Dispose();}
        string query=search.Text.Trim();
        AddEntry("Files","files","",null,query);AddEntry("Text editor","editor","",null,query);
        foreach(var app in apps) AddEntry(app.Name,"launch",app.Path,app.Args,query);
        if(entries.Controls.Count==0) entries.Controls.Add(new Label {Text="No matching apps. Browse to open another application.",Width=320,Height=60,Padding=new Padding(4,10,4,0)});
        entries.ResumeLayout();ApplyTheme();
    }
    void AddEntry(string name,string action,string path,string[] args,string query) {
        if(query.Length>0 && name.IndexOf(query,StringComparison.CurrentCultureIgnoreCase)<0) return;
        var button=DesktopBridge.Button("launch"+name.Replace(" ",""),name,(s,e)=>launch(action,path,args));
        button.AutoSize=false;button.TextAlign=ContentAlignment.MiddleLeft;button.Padding=new Padding(10,0,0,0);button.Height=38;button.Width=Math.Max(80,entries.ClientSize.Width-24);
        entries.Controls.Add(button);
    }
    protected override void Dispose(bool disposing) { if(disposing) Font.Dispose();base.Dispose(disposing); }
}

sealed class DesktopFiles : Form {
    readonly TextBox address=new TextBox();
    readonly ListView files=new ListView();
    readonly Label status=new Label();
    readonly string root;
    readonly Stack<string> history=new Stack<string>();
    string current;
    public DesktopFiles(string initial) {
        root=Path.GetFullPath(Environment.GetEnvironmentVariable("FEATHER_APP_DATA"));
        Name="DesktopFiles";Text="Files";ClientSize=new Size(780,500);MinimumSize=new Size(460,300);Font=new Font("Segoe UI",9f);KeyPreview=true;
        var bar=new FlowLayoutPanel {Dock=DockStyle.Top,Height=42,WrapContents=false};
        bar.Controls.Add(DesktopBridge.Button("filesBack","Back",(s,e)=>{if(history.Count>0) Navigate(history.Pop(),false);}));
        bar.Controls.Add(DesktopBridge.Button("filesUp","Up",(s,e)=>Up()));
        bar.Controls.Add(DesktopBridge.Button("filesHome","Shared files",(s,e)=>Navigate(root,true)));
        bar.Controls.Add(DesktopBridge.Button("newFolder","New folder",(s,e)=>NewItem(true)));
        bar.Controls.Add(DesktopBridge.Button("newTextFile","New text file",(s,e)=>NewItem(false)));
        bar.Controls.Add(DesktopBridge.Button("openWith","Open with…",(s,e)=>OpenWith()));
        address.Name="filesAddress";address.AccessibleName="Folder path";address.Dock=DockStyle.Top;
        address.KeyDown+=(s,e)=>{if(e.KeyCode==Keys.Enter) {Navigate(address.Text,true);e.SuppressKeyPress=true;}};
        files.Name="fileList";files.AccessibleName="Files";files.Dock=DockStyle.Fill;files.View=View.Details;files.FullRowSelect=true;files.MultiSelect=false;files.HideSelection=false;
        files.Columns.Add("Name",290);files.Columns.Add("Modified",150);files.Columns.Add("Type",110);files.Columns.Add("Size",90);
        files.ItemActivate+=(s,e)=>OpenSelected();
        KeyDown+=(s,e)=>{
            if(e.KeyCode==Keys.F5) { RefreshFiles();e.Handled=true; }
            if(e.KeyCode==Keys.Back || e.Alt && e.KeyCode==Keys.Up) { Up();e.Handled=true; }
            if(e.KeyCode==Keys.F2) { RenameSelected();e.Handled=true; }
            if(e.Control && e.Shift && e.KeyCode==Keys.N) { NewItem(true);e.Handled=true; }
        };
        var menu=new ContextMenuStrip();menu.Items.Add("Open",null,(s,e)=>OpenSelected());menu.Items.Add("Open with…",null,(s,e)=>OpenWith());menu.Items.Add("Rename",null,(s,e)=>RenameSelected());menu.Items.Add("Refresh",null,(s,e)=>RefreshFiles());files.ContextMenuStrip=menu;
        status.Name="filesStatus";status.Dock=DockStyle.Bottom;status.Height=28;status.Padding=new Padding(8,5,0,0);
        Controls.Add(files);Controls.Add(status);Controls.Add(address);Controls.Add(bar);
        DesktopBridge.Theme(this);Navigate(string.IsNullOrEmpty(initial)?root:initial,false);
        FormClosed+=(s,e)=>menu.Dispose();
    }
    void Navigate(string path,bool remember) {
        try {
            path=Path.GetFullPath(Path.IsPathRooted(path)?path:Path.Combine(current??root,path));
            if(!path.Equals(root,StringComparison.OrdinalIgnoreCase) && !path.StartsWith(root+Path.DirectorySeparatorChar,StringComparison.OrdinalIgnoreCase)) throw new IOException("Choose a folder inside Shared files.");
            if(!Directory.Exists(path)) throw new IOException("This folder is no longer available.");
            if(remember && current!=null && current!=path) history.Push(current);
            current=path;address.Text=path;RefreshFiles();
        } catch(Exception ex) {status.Text=ex.Message;}
    }
    void Up() {if(current!=root) Navigate(Path.GetDirectoryName(current),true);}
    void RefreshFiles() {
        try {
            var directories=Directory.GetDirectories(current);var paths=Directory.GetFiles(current);Array.Sort(directories,StringComparer.CurrentCultureIgnoreCase);Array.Sort(paths,StringComparer.CurrentCultureIgnoreCase);
            files.BeginUpdate();files.Items.Clear();
            foreach(string path in directories) AddFile(path,true);
            foreach(string path in paths) AddFile(path,false);
            files.EndUpdate();status.Text=(directories.Length+paths.Length)+" items · Enter to open · F2 to rename";
        } catch(Exception ex) {files.EndUpdate();status.Text=ex.Message;}
    }
    void AddFile(string path,bool folder) {
        var item=new ListViewItem((folder?"▸  ":"    ")+Path.GetFileName(path));item.Tag=path;
        item.SubItems.Add(File.GetLastWriteTime(path).ToString("yyyy-MM-dd HH:mm"));item.SubItems.Add(folder?"Folder":Path.GetExtension(path));
        item.SubItems.Add(folder?"":FormatSize(new FileInfo(path).Length));files.Items.Add(item);
    }
    static string FormatSize(long value) {return value<1024?value+" B":value<1048576?(value/1024d).ToString("0.#")+" KB":(value/1048576d).ToString("0.#")+" MB";}
    string Selected { get {return files.SelectedItems.Count==0?null:(string)files.SelectedItems[0].Tag;} }
    void OpenSelected() {
        string path=Selected;if(path==null) return;
        if(Directory.Exists(path)) {Navigate(path,true);return;}
        try {DesktopBridge.Request(this,"editor",path,null);status.Text="Opening "+Path.GetFileName(path)+"…";} catch(Exception ex) {status.Text=ex.Message;}
    }
    void OpenWith() {
        string path=Selected;if(path==null || Directory.Exists(path)) {status.Text="Select a file first.";return;}
        using(var dialog=new OpenFileDialog {Title="Choose an application",Filter="Windows applications (*.exe)|*.exe"}) if(dialog.ShowDialog(this)==DialogResult.OK) {
            try {DesktopBridge.Request(this,"launch",dialog.FileName,new[]{path});} catch(Exception ex) {status.Text=ex.Message;}
        }
    }
    void NewItem(bool folder) {
        string name=Prompt(folder?"New folder":"New text file",folder?"New folder":"Untitled.txt");if(name==null) return;
        try {
            string path=ChildName(name);
            if(File.Exists(path) || Directory.Exists(path)) throw new IOException("An item with that name already exists.");
            if(folder) Directory.CreateDirectory(path);else using(File.Create(path)) {}
            RefreshFiles();
            foreach(ListViewItem item in files.Items) if((string)item.Tag==path) {item.Selected=true;item.EnsureVisible();}
            if(!folder) DesktopBridge.Request(this,"editor",path,null);
        } catch(Exception ex) {status.Text=ex.Message;}
    }
    string ChildName(string name) {
        name=name.Trim();if(name.Length==0 || name=="." || name==".." || name.IndexOfAny(Path.GetInvalidFileNameChars())>=0 || name.EndsWith(".") || name.EndsWith(" ")) throw new IOException("Enter a valid file or folder name.");
        return Path.Combine(current,name);
    }
    void RenameSelected() {
        string path=Selected;if(path==null) return;
        string name=Prompt("Rename",Path.GetFileName(path));if(name==null) return;
        try {string next=ChildName(name);if(Directory.Exists(path)) Directory.Move(path,next);else File.Move(path,next);RefreshFiles();} catch(Exception ex) {status.Text=ex.Message;}
    }
    string Prompt(string title,string value) {
        using(var dialog=new Form {Name="FileNameDialog",Text=title,FormBorderStyle=FormBorderStyle.FixedDialog,ClientSize=new Size(380,105),StartPosition=FormStartPosition.CenterParent,MaximizeBox=false,MinimizeBox=false,Font=Font}) {
            var input=new TextBox {Name="fileName",Text=value,AccessibleName="Name"};input.SetBounds(16,16,348,25);
            var ok=DesktopBridge.Button("confirmFileName","OK",(s,e)=>dialog.DialogResult=DialogResult.OK);ok.SetBounds(190,57,80,30);
            var cancel=DesktopBridge.Button("cancelFileName","Cancel",(s,e)=>dialog.DialogResult=DialogResult.Cancel);cancel.SetBounds(280,57,84,30);
            dialog.Controls.AddRange(new Control[]{input,ok,cancel});dialog.AcceptButton=ok;dialog.CancelButton=cancel;DesktopBridge.Theme(dialog);
            dialog.Shown+=(s,e)=>{input.Focus();input.SelectAll();};return dialog.ShowDialog(this)==DialogResult.OK?input.Text:null;
        }
    }
    protected override void Dispose(bool disposing) {if(disposing) Font.Dispose();base.Dispose(disposing);}
}

sealed class DesktopDocumentBox : TextBox {
    protected override void WndProc(ref Message message) {
        base.WndProc(ref message);
        // Multiline EDIT does not emit EN_CHANGE for WM_SETTEXT. Native UIA
        // fills still need the same dirty-state handling as keyboard edits.
        if(message.Msg==0x000c) OnTextChanged(EventArgs.Empty);
    }
}

sealed class DesktopEditor : Form {
    readonly TextBox editor=new DesktopDocumentBox();
    readonly Label status=new Label();
    string path;
    string savedText="";
    bool dirty,loading;
    public DesktopEditor(string initial) {
        Name="DesktopEditor";Text="Text editor";ClientSize=new Size(740,500);MinimumSize=new Size(360,240);Font=new Font("Segoe UI",9f);
        var bar=new FlowLayoutPanel {Dock=DockStyle.Top,Height=42,WrapContents=false};
        bar.Controls.Add(DesktopBridge.Button("saveDocument","Save",(s,e)=>Save(false)));
        bar.Controls.Add(DesktopBridge.Button("saveDocumentAs","Save as…",(s,e)=>Save(true)));
        editor.Name="documentText";editor.AccessibleName="Document";editor.Multiline=true;editor.AcceptsReturn=true;editor.AcceptsTab=true;editor.ScrollBars=ScrollBars.Both;editor.WordWrap=false;editor.Dock=DockStyle.Fill;editor.Font=new Font("Consolas",11f);editor.MaxLength=8*1024*1024;
        editor.TextChanged+=(s,e)=>{if(!loading) {dirty=editor.Text!=savedText;UpdateTitle();}};
        editor.KeyDown+=(s,e)=>{if(e.Control && e.KeyCode==Keys.S) {Save(e.Shift);e.SuppressKeyPress=true;}};
        status.Name="documentStatus";status.Dock=DockStyle.Bottom;status.Height=28;status.Padding=new Padding(8,5,0,0);
        Controls.Add(editor);Controls.Add(status);Controls.Add(bar);DesktopBridge.Theme(this);
        if(!string.IsNullOrEmpty(initial)) {
            try {
                var file=new FileInfo(initial);if(file.Length>8*1024*1024) throw new IOException("This file is too large for Text editor. Use Open with in Files.");
                string text=File.ReadAllText(initial,new UTF8Encoding(false,true));if(text.IndexOf('\0')>=0) throw new IOException("This file needs another application. Use Open with in Files.");
                loading=true;editor.Text=text;savedText=editor.Text;loading=false;path=initial;status.Text=path;
            } catch(Exception ex) {status.Text=ex.Message;editor.ReadOnly=true;bar.Enabled=false;}
        }
        UpdateTitle();Shown+=(s,e)=>editor.Focus();
        FormClosing+=(s,e)=>{
            dirty=editor.Text!=savedText;
            if(!dirty) return;
            var choice=MessageBox.Show(this,"Save changes to "+(path==null?"Untitled":Path.GetFileName(path))+"?","Unsaved changes",MessageBoxButtons.YesNoCancel,MessageBoxIcon.Question);
            e.Cancel=choice==DialogResult.Cancel || choice==DialogResult.Yes && !Save(false);
        };
    }
    void UpdateTitle() {Text=(dirty?"* ":"")+(path==null?"Untitled":Path.GetFileName(path))+" — Text editor";}
    bool Save(bool saveAs) {
        string destination=path;
        if(saveAs || destination==null) using(var dialog=new SaveFileDialog {Title="Save document",Filter="Text files (*.txt)|*.txt|All files (*.*)|*.*",FileName=destination==null?"Untitled.txt":Path.GetFileName(destination),InitialDirectory=destination==null?Environment.GetEnvironmentVariable("FEATHER_APP_DATA"):Path.GetDirectoryName(destination)}) {
            if(dialog.ShowDialog(this)!=DialogResult.OK) return false;destination=dialog.FileName;
        }
        try {
            // Replace from the same directory so a failed write leaves the old
            // document intact, including when saving an existing imported file.
            string temporary=Path.Combine(Path.GetDirectoryName(destination),".feather-save-"+Guid.NewGuid().ToString("N"));
            try {File.WriteAllText(temporary,editor.Text,new UTF8Encoding(false));if(File.Exists(destination)) File.Replace(temporary,destination,null);else File.Move(temporary,destination);}
            finally {if(File.Exists(temporary)) File.Delete(temporary);}
            path=destination;savedText=editor.Text;dirty=false;status.Text="Saved · "+path;UpdateTitle();return true;
        } catch(Exception ex) {status.Text=ex.Message;return false;}
    }
    protected override void Dispose(bool disposing) {if(disposing) {editor.Font.Dispose();Font.Dispose();}base.Dispose(disposing);}
}
