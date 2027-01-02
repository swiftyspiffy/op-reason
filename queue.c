#include "dialog_ui.h"
#include "dialog.h"

static const char styles[] =
    "button.row {background: #252b36; border: 1px solid #394455; padding: 12px 15px;"
    "            font-size: 14px; font-weight: normal; border-radius: 11px;}"
    "button.row:hover {background: #2c3441; border-color: #57677f;}"
    "button.row:checked {background: #233552; border-color: #649fff;}"
    "button.queue-action:disabled {filter: none;}"
    ".reason {color: #f5f7fb; font-size: 15px; font-weight: 600;}"
    ".new {color: #a5ceff; background: #2c4364; font-size: 12px; font-weight: 600;"
    "      padding: 3px 8px; border-radius: 6px;}"
    ".queue-action {padding: 10px 18px;}"
    "button.allow-all {min-width: 90px;}"
    "button.deny-all {color: #ffb4af; background: transparent; padding: 10px 12px;}"
    "button.deny-all:hover {background: #493136;}"
    "button.row check {background: #1c2028; border: 1px solid #7e8da6; border-radius: 5px;"
    "                  min-height: 17px; min-width: 17px;}"
    "button.row check:checked {background: #3474dc; border-color: #649fff; color: white;}";

static struct {
    GtkWidget *button, *badge;
    gboolean allowed, withdrawn;
} rows[QUEUE_LIMIT];
static GtkBox *list;
static gint64 allow_all_after;
static int count;
static gboolean finished;
static GtkWidget *subtitle, *hint, *deny_all, *allow_all, *allow_selected;

static GtkWidget *text(const char *value, const char *style) {
    GtkWidget *label = gtk_label_new(value);
    gtk_label_set_xalign(GTK_LABEL(label), 0);
    gtk_label_set_wrap(GTK_LABEL(label), TRUE);
    gtk_label_set_wrap_mode(GTK_LABEL(label), PANGO_WRAP_WORD_CHAR);
    gtk_label_set_max_width_chars(GTK_LABEL(label), 55);
    gtk_widget_add_css_class(label, style);
    return label;
}

static gboolean selected(int i) {
    return !rows[i].withdrawn && gtk_toggle_button_get_active(GTK_TOGGLE_BUTTON(rows[i].button));
}

static void refresh(void) {
    int checked = 0, pending = 0;
    for (int i = 0; i < count; i++) {
        checked += selected(i);
        pending += !rows[i].withdrawn;
    }
    char summary[96];
    g_snprintf(summary, sizeof summary, "%d pending   ·   %d selected", pending, checked);
    gtk_label_set_text(GTK_LABEL(subtitle), summary);
    g_snprintf(summary, sizeof summary, "Allow all (%d)", pending);
    gtk_button_set_label(GTK_BUTTON(allow_all), summary);
    gtk_widget_set_sensitive(allow_selected, checked != 0);
    if (checked) {
        g_snprintf(summary, sizeof summary, "Your selection will allow %d and deny %d.", checked, pending - checked);
        gtk_label_set_text(GTK_LABEL(hint), summary);
    } else {
        gtk_label_set_text(GTK_LABEL(hint), "Select requests to allow. Unchecked requests will be denied.");
    }
}

static void decide(GtkWidget *action, gpointer data) {
    if (finished || !gtk_widget_is_sensitive(action)) return;
    finished = TRUE;
    gboolean any_allowed = FALSE;
    for (int i = 0; i < count; i++) {
        rows[i].allowed = !rows[i].withdrawn && (action == allow_all || (action == allow_selected && selected(i)));
        any_allowed |= rows[i].allowed;
    }
    dialog_finish(any_allowed);
}

static void selection_changed(GtkToggleButton *button, gpointer data) {
    if (!finished) refresh();
}

static gboolean unlock_all(GtkWidget *widget, GdkFrameClock *clock, gpointer data) {
    if (g_get_monotonic_time() < allow_all_after) return G_SOURCE_CONTINUE;
    gtk_widget_set_sensitive(widget, TRUE);
    allow_all_after = 0;
    return G_SOURCE_REMOVE;
}

void queue_add(const char *reason, const char *command, const char *target,
               const char *source, const char *extra, int incoming) {
    if (finished || count >= QUEUE_LIMIT) return;
    int i = count++;
    if (incoming) {
        // Cancel a click already in progress before expanding Allow all.
        gtk_widget_set_sensitive(allow_all, FALSE);
        if (!allow_all_after) gtk_widget_add_tick_callback(allow_all, unlock_all, NULL, NULL);
        allow_all_after = g_get_monotonic_time() + 500 * G_TIME_SPAN_MILLISECOND;
    }
    GtkWidget *button = gtk_toggle_button_new();
    rows[i].button = button;
    rows[i].allowed = rows[i].withdrawn = FALSE;
    gtk_widget_add_css_class(button, "row");
    GtkBox *line = GTK_BOX(gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 13));
    gtk_button_set_child(GTK_BUTTON(button), GTK_WIDGET(line));

    // The whole row is one keyboard and pointer target.
    GtkWidget *check = gtk_check_button_new();
    gtk_widget_set_can_target(check, FALSE);
    gtk_widget_set_focusable(check, FALSE);
    g_object_bind_property(button, "active", check, "active", G_BINDING_SYNC_CREATE);
    gtk_box_append(line, check);
    GtkBox *info = GTK_BOX(gtk_box_new(GTK_ORIENTATION_VERTICAL, 5));
    gtk_widget_set_hexpand(GTK_WIDGET(info), TRUE);
    gtk_box_append(line, GTK_WIDGET(info));
    gtk_box_append(info, text(reason, "reason"));
    GtkBox *operation = GTK_BOX(gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 12));
    GtkWidget *verb = text(command, "value");
    if (g_utf8_strlen(command, -1) <= 28) gtk_label_set_wrap(GTK_LABEL(verb), FALSE);
    gtk_widget_set_valign(verb, GTK_ALIGN_START);
    gtk_box_append(operation, verb);
    if (*target) {
        GtkWidget *name = text(target, "value");
        gtk_widget_add_css_class(name, "target");
        gtk_box_append(operation, name);
    }
    gtk_box_append(info, GTK_WIDGET(operation));
    if (*extra) {
        char **lines = g_strsplit(extra, "\n", -1);
        for (int i = 0; lines[i]; i++) {
            GtkWidget *details = text(lines[i], "value");
            if (g_str_has_prefix(lines[i], "Warning  ")) gtk_widget_add_css_class(details, "urgent");
            gtk_box_append(info, details);
        }
        g_strfreev(lines);
    }
    gtk_box_append(info, text(source, "muted"));
    rows[i].badge = text("New", "new");
    gtk_label_set_wrap(GTK_LABEL(rows[i].badge), FALSE);
    gtk_widget_set_valign(rows[i].badge, GTK_ALIGN_CENTER);
    gtk_widget_set_visible(rows[i].badge, incoming);
    gtk_box_append(line, rows[i].badge);
    g_signal_connect(button, "toggled", G_CALLBACK(selection_changed), NULL);
    gtk_box_append(list, button);
    refresh();
}

void queue_withdraw(int i) {
    if (i < 0 || i >= count || rows[i].withdrawn) return;
    rows[i].withdrawn = TRUE;
    gtk_toggle_button_set_active(GTK_TOGGLE_BUTTON(rows[i].button), FALSE);
    gtk_widget_set_sensitive(rows[i].button, FALSE);
    gtk_label_set_text(GTK_LABEL(rows[i].badge), "Withdrawn");
    gtk_widget_set_visible(rows[i].badge, TRUE);
    refresh();
}

int queue_allowed(int i) {
    return finished && i >= 0 && i < count && rows[i].allowed && !rows[i].withdrawn;
}

static GtkWidget *action(GtkWidget *bar, const char *name, const char *style) {
    GtkWidget *button = gtk_button_new_with_label(name);
    gtk_widget_add_css_class(button, style);
    gtk_box_append(GTK_BOX(bar), button);
    return button;
}

int queue_open(const char *activation, int preview) {
    const char *title = preview ? "1Password access   ·   Queue preview" : "1Password access";
    GtkWidget *box = dialog_base(title, "", 600, &subtitle);
    if (!box) return 0;
    dialog_style(styles);
    GtkWidget *scroll = gtk_scrolled_window_new();
    gtk_scrolled_window_set_policy(GTK_SCROLLED_WINDOW(scroll), GTK_POLICY_NEVER, GTK_POLICY_AUTOMATIC);
    gtk_scrolled_window_set_max_content_height(GTK_SCROLLED_WINDOW(scroll), 420);
    // Keep the action bar in place as requests arrive.
    gtk_scrolled_window_set_min_content_height(GTK_SCROLLED_WINDOW(scroll), 420);
    gtk_box_append(GTK_BOX(box), scroll);
    list = GTK_BOX(gtk_box_new(GTK_ORIENTATION_VERTICAL, 10));
    gtk_scrolled_window_set_child(GTK_SCROLLED_WINDOW(scroll), GTK_WIDGET(list));
    finished = FALSE;
    count = 0;
    allow_all_after = 0;

    GtkBox *note = GTK_BOX(gtk_box_new(GTK_ORIENTATION_VERTICAL, 5));
    hint = text("", "hint");
    gtk_box_append(note, hint);
    gtk_box_append(note, text(preview ? "This preview will not run any 1Password commands." :
        "1Password may ask you to confirm each command separately.", "muted"));
    gtk_box_append(GTK_BOX(box), GTK_WIDGET(note));
    GtkWidget *bar = dialog_controls(box, scroll, activation ? activation : "");
    deny_all = action(bar, "Deny all", "deny-all");
    GtkWidget *space = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 0);
    gtk_widget_set_hexpand(space, TRUE);
    gtk_box_append(GTK_BOX(bar), space);
    allow_all = action(bar, "Allow all", "queue-action");
    gtk_widget_add_css_class(allow_all, "allow-all");
    allow_selected = action(bar, "Allow selected", "queue-action");
    gtk_widget_add_css_class(allow_selected, "allow");
    g_signal_connect(deny_all, "clicked", G_CALLBACK(decide), NULL);
    g_signal_connect(allow_all, "clicked", G_CALLBACK(decide), NULL);
    g_signal_connect(allow_selected, "clicked", G_CALLBACK(decide), NULL);
    refresh();
    return 1;
}
