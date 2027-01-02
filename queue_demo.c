// Fictional data only. All decisions stay in this preview window.
#include "dialog_ui.h"
#include "dialog.h"

static const struct {
    const char *reason, *command, *target, *source;
} samples[] = {
    {"Restart the staging API", "op read", "op://Staging/Deployment/token",
     "Codex  ·  PID 4182   /   example-api  ·  main"},
    {"Check the database migration", "op read", "op://Staging/Postgres/password",
     "Codex  ·  PID 4182   /   example-api  ·  main"},
    {"Identify the package publisher", "op item get", "Build / Registry  ·  field: username",
     "Claude Code  ·  PID 7741   /   release-tools  ·  publish"},
    {"Send the build report to the team", "op read", "op://Build/Notifications/webhook",
     "Claude Code  ·  PID 7741   /   release-tools  ·  publish"},
};

static const char styles[] =
    "button.row {background: #252b36; border: 1px solid #394455; padding: 12px 15px;"
    "            font-size: 14px; font-weight: normal; border-radius: 11px;}"
    "button.row:hover {background: #2c3441; border-color: #57677f;}"
    "button.row:checked {background: #233552; border-color: #649fff;}"
    "button.queue-action:disabled {filter: none;}"
    ".reason {color: #f5f7fb; font-size: 15px; font-weight: 600;}"
    ".new {color: #a5ceff; background: #2c4364; font-size: 12px; font-weight: 600;"
    "      padding: 3px 8px; border-radius: 6px;}"
    ".incoming {border: 1px dashed #424956; border-radius: 11px;}"
    ".queue-action {padding: 10px 18px;}"
    "button.allow-all {min-width: 90px;}"
    "button.deny-all {color: #ffb4af; background: transparent; padding: 10px 12px;}"
    "button.deny-all:hover {background: #493136;}"
    "button.row check {background: #1c2028; border: 1px solid #7e8da6; border-radius: 5px;"
    "                  min-height: 17px; min-width: 17px;}"
    "button.row check:checked {background: #3474dc; border-color: #649fff; color: white;}";

static struct {
    GtkWidget *button;
    gboolean allowed;
} rows[G_N_ELEMENTS(samples)];
static int count;
static gboolean finished;
static GtkWidget *subtitle, *hint, *deny_all, *allow_all, *allow_selected;

static GtkWidget *text(const char *value, const char *style) {
    GtkWidget *label = gtk_label_new(value);
    gtk_label_set_xalign(GTK_LABEL(label), 0);
    gtk_widget_add_css_class(label, style);
    return label;
}

static gboolean selected(int i) {
    return gtk_toggle_button_get_active(GTK_TOGGLE_BUTTON(rows[i].button));
}

static void refresh(void) {
    int checked = 0;
    for (int i = 0; i < count; i++) checked += selected(i);
    char summary[96];
    g_snprintf(summary, sizeof summary, "%d pending   ·   %d selected", count, checked);
    gtk_label_set_text(GTK_LABEL(subtitle), summary);
    g_snprintf(summary, sizeof summary, "Allow all (%d)", count);
    gtk_button_set_label(GTK_BUTTON(allow_all), summary);
    gtk_widget_set_sensitive(allow_selected, checked != 0);
    if (checked) {
        g_snprintf(summary, sizeof summary, "Your selection will allow %d and deny %d.", checked, count - checked);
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
        rows[i].allowed = action == allow_all || (action == allow_selected && selected(i));
        any_allowed |= rows[i].allowed;
    }
    dialog_finish(any_allowed);
}

static void selection_changed(GtkToggleButton *button, gpointer data) {
    if (!finished) refresh();
}

static GtkWidget *sample_row(int i) {
    GtkWidget *button = gtk_toggle_button_new();
    rows[i].button = button;
    rows[i].allowed = FALSE;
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
    gtk_box_append(info, text(samples[i].reason, "reason"));
    GtkBox *command = GTK_BOX(gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 12));
    gtk_box_append(command, text(samples[i].command, "value"));
    GtkWidget *target = text(samples[i].target, "value");
    gtk_widget_add_css_class(target, "target");
    gtk_box_append(command, target);
    gtk_box_append(info, GTK_WIDGET(command));
    gtk_box_append(info, text(samples[i].source, "muted"));

    if (i == G_N_ELEMENTS(samples) - 1) {
        GtkWidget *badge = text("New", "new");
        gtk_widget_set_valign(badge, GTK_ALIGN_CENTER);
        gtk_box_append(line, badge);
    }
    g_signal_connect(button, "toggled", G_CALLBACK(selection_changed), NULL);
    return button;
}

static gboolean arrive(GtkWidget *slot, GdkFrameClock *clock, gpointer data) {
    gint64 *next = data;
    if (finished) return G_SOURCE_REMOVE;
    gint64 now = gdk_frame_clock_get_frame_time(clock);
    if (now < *next) return G_SOURCE_CONTINUE;
    if (count < (int)G_N_ELEMENTS(samples)) {
        // Cancel any click already in progress before expanding "Allow all".
        gtk_widget_set_sensitive(allow_all, FALSE);
        gtk_stack_set_visible_child(GTK_STACK(slot), rows[count].button);
        count++;
        refresh();
        *next = now + 500 * G_TIME_SPAN_MILLISECOND;
        return G_SOURCE_CONTINUE;
    }
    gtk_widget_set_sensitive(allow_all, TRUE);
    return G_SOURCE_REMOVE;
}

static GtkWidget *action(GtkWidget *bar, const char *name, const char *style) {
    GtkWidget *button = gtk_button_new_with_label(name);
    gtk_widget_add_css_class(button, style);
    gtk_box_append(GTK_BOX(bar), button);
    return button;
}

int queue_demo_open(const char *activation) {
    GtkWidget *box = dialog_base("1Password access   ·   Queue preview", "", 600, &subtitle);
    if (!box) return 0;
    dialog_style(styles);
    GtkWidget *scroll = gtk_scrolled_window_new();
    gtk_scrolled_window_set_policy(GTK_SCROLLED_WINDOW(scroll), GTK_POLICY_NEVER, GTK_POLICY_AUTOMATIC);
    gtk_scrolled_window_set_max_content_height(GTK_SCROLLED_WINDOW(scroll), 420);
    gtk_scrolled_window_set_propagate_natural_height(GTK_SCROLLED_WINDOW(scroll), TRUE);
    gtk_box_append(GTK_BOX(box), scroll);
    GtkBox *list = GTK_BOX(gtk_box_new(GTK_ORIENTATION_VERTICAL, 10));
    gtk_scrolled_window_set_child(GTK_SCROLLED_WINDOW(scroll), GTK_WIDGET(list));
    finished = FALSE;
    count = G_N_ELEMENTS(samples) - 1;
    for (int i = 0; i < count; i++) gtk_box_append(list, sample_row(i));

    // Reserve the last slot so an arrival never moves the action buttons.
    GtkWidget *last_slot = gtk_stack_new();
    GtkWidget *placeholder = text("Another sample request will arrive shortly", "muted");
    gtk_label_set_xalign(GTK_LABEL(placeholder), 0.5);
    gtk_widget_add_css_class(placeholder, "incoming");
    gtk_stack_add_child(GTK_STACK(last_slot), placeholder);
    gtk_stack_add_child(GTK_STACK(last_slot), sample_row(count));
    gtk_box_append(list, last_slot);
    static gint64 arrival;
    arrival = g_get_monotonic_time() + 6 * G_TIME_SPAN_SECOND;
    gtk_widget_add_tick_callback(last_slot, arrive, &arrival, NULL);

    GtkBox *note = GTK_BOX(gtk_box_new(GTK_ORIENTATION_VERTICAL, 5));
    hint = text("", "hint");
    gtk_box_append(note, hint);
    gtk_box_append(note, text("This preview will not run any 1Password commands.", "muted"));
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
