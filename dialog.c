#include "dialog_ui.h"
#include "dialog.h"

static GtkWindow *window;
static GtkLabel *timer;
static GtkWidget *details, *actions;
static gint64 unlock_at;
static int decision, last_second;

static const char css[] =
    "window.request {background: #1c2028; color: #f5f7fb; font-family: 'Inter', 'Cantarell', sans-serif; font-size: 14px;}"
    ".body {padding: 24px; border: 1px solid #424956; border-radius: 14px;}"
    ".lock {background: #283e60; color: #96c2ff; border-radius: 13px; padding: 11px;}"
    ".title {font-weight: 700; font-size: 17px;}"
    ".muted {color: #b4bdcd; font-size: 13px;}"
    ".time {font-family: monospace; font-size: 13px; color: #bbc7d9;}"
    ".urgent, .value.urgent {color: #ffb78c;}"
    ".why {font-size: 19px; font-weight: 600; margin-bottom: 18px;}"
    ".details {background: #252b36; border-radius: 11px; padding: 16px; border: 1px solid #343e4d;}"
    ".value {font-family: 'JetBrains Mono', monospace; font-size: 13px; color: #e5efff;}"
    ".target {color: #9fcaff;}"
    "button {background: #333b48; color: white; box-shadow: none; border: none; text-shadow: none;"
    "        font-weight: 600; padding: 10px; border-radius: 9px; min-height: 22px;}"
    "button:hover {background: #404a5a;}"
    "button.allow {background: #3474dc;}"
    "button.allow:hover {background: #4181f0;}"
    "button:disabled {opacity: 0.55;}"
    "button:focus-visible {outline: 2px solid #a9cbff; outline-offset: 2px;}";

static void append(GtkWidget *box, GtkWidget *child) {
    gtk_box_append(GTK_BOX(box), child);
}

static GtkWidget *label(const char *text, const char *style) {
    GtkWidget *widget = gtk_label_new(text);
    gtk_label_set_xalign(GTK_LABEL(widget), 0);
    gtk_label_set_wrap(GTK_LABEL(widget), TRUE);
    gtk_label_set_wrap_mode(GTK_LABEL(widget), PANGO_WRAP_WORD_CHAR);
    gtk_label_set_max_width_chars(GTK_LABEL(widget), 36);
    gtk_widget_add_css_class(widget, style);
    return widget;
}

void dialog_row(int n, const char *name, const char *text) {
    if (!*text) return;
    GtkWidget *key = label(name, "muted");
    gtk_widget_set_valign(key, GTK_ALIGN_START);
    GtkWidget *value = label(text, "value");
    if (n == 1) gtk_widget_add_css_class(value, "target");
    if (g_str_equal(name, "Warning")) gtk_widget_add_css_class(value, "urgent");
    gtk_widget_set_hexpand(value, TRUE);
    gtk_grid_attach(GTK_GRID(details), key, 0, n, 1, 1);
    gtk_grid_attach(GTK_GRID(details), value, 1, n, 1, 1);
}

void dialog_finish(gboolean approved) {
    if (!unlock_at && !decision) decision = approved ? 1 : -1;
}
static void clicked(GtkButton *button, gpointer data) {
    dialog_finish(GPOINTER_TO_INT(data) == 1);
}
static gboolean deny_close(GtkWindow *win, gpointer data) {
    dialog_finish(FALSE);
    return TRUE;
}
static gboolean key_pressed(GtkEventControllerKey *keys, guint key, guint code,
                            GdkModifierType mods, gpointer data) {
    if (key != GDK_KEY_Escape) return FALSE;
    return deny_close(window, NULL);
}

void dialog_style(const char *css) {
    GtkCssProvider *style = gtk_css_provider_new();
#if GTK_CHECK_VERSION(4, 12, 0)
    gtk_css_provider_load_from_string(style, css);
#else
    gtk_css_provider_load_from_data(style, css, -1);
#endif
    gtk_style_context_add_provider_for_display(gdk_display_get_default(),
        GTK_STYLE_PROVIDER(style), GTK_STYLE_PROVIDER_PRIORITY_APPLICATION);
    g_object_unref(style);
}

GtkWidget *dialog_base(const char *title, const char *caller, int width, GtkWidget **subtitle) {
    if (!gtk_init_check()) return NULL;
    GtkIconTheme *theme = gtk_icon_theme_get_for_display(gdk_display_get_default());
    gboolean has_logo = gtk_icon_theme_has_icon(theme, "1password");
    if (!window) {
        dialog_style(css);
        window = GTK_WINDOW(gtk_window_new());
        gtk_window_set_title(window, "op-reason — 1Password access");
        gtk_window_set_resizable(window, FALSE);
        gtk_window_set_decorated(window, FALSE);
        gtk_widget_add_css_class(GTK_WIDGET(window), "request");
        gtk_window_set_icon_name(window, has_logo ? "1password" : "dialog-password-symbolic");
        g_signal_connect(window, "close-request", G_CALLBACK(deny_close), NULL);
        GtkEventController *keys = gtk_event_controller_key_new();
        g_signal_connect(keys, "key-pressed", G_CALLBACK(key_pressed), NULL);
        gtk_widget_add_controller(GTK_WIDGET(window), keys);
    }
    // A second request can replace the contents of an open review. Keep
    // the original window and do not request focus a second time.
    decision = 0;
    last_second = -1;
    gtk_window_set_default_size(window, width, -1);

    GtkWidget *box = gtk_box_new(GTK_ORIENTATION_VERTICAL, 21);
    gtk_widget_add_css_class(box, "body");
    gtk_window_set_child(window, box);
    GtkWidget *handle = gtk_window_handle_new();
    GtkWidget *header = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 13);
    gtk_window_handle_set_child(GTK_WINDOW_HANDLE(handle), header);
    append(box, handle);
    GtkWidget *icon = gtk_image_new_from_icon_name(has_logo ? "1password" : "changes-prevent-symbolic");
    gtk_image_set_pixel_size(GTK_IMAGE(icon), has_logo ? 48 : 23);
    if (!has_logo) gtk_widget_add_css_class(icon, "lock");
    gtk_widget_set_valign(icon, GTK_ALIGN_CENTER);
    append(header, icon);
    GtkWidget *identity = gtk_box_new(GTK_ORIENTATION_VERTICAL, 3);
    gtk_widget_set_hexpand(identity, TRUE);
    append(identity, label(title, "title"));
    GtkWidget *sub = label(caller, "muted");
    append(identity, sub);
    if (subtitle) *subtitle = sub;
    append(header, identity);
    timer = GTK_LABEL(label("", "time"));
    gtk_label_set_wrap(timer, FALSE);
    gtk_label_set_width_chars(timer, 5);
    gtk_label_set_xalign(timer, 1.0);
    append(header, GTK_WIDGET(timer));
    return box;
}

GtkWidget *dialog_controls(GtkWidget *box, GtkWidget *scroll, const char *activation) {
    actions = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 12);
    append(box, actions);
    if (activation) {
        // An empty token still means the user opened the notification.
        if (*activation) gtk_window_set_startup_id(window, activation);
        gtk_widget_set_sensitive(actions, FALSE);
        unlock_at = g_get_monotonic_time() + 500 * G_TIME_SPAN_MILLISECOND;
        gtk_window_set_focus(window, scroll);
    }
    return actions;
}

int dialog_open(const char *title, const char *caller, const char *why, const char *activation) {
    GtkWidget *box = dialog_base(title, caller, 488, NULL);
    if (!box) return 0;
    GtkWidget *scroll = gtk_scrolled_window_new();
    gtk_scrolled_window_set_policy(GTK_SCROLLED_WINDOW(scroll), GTK_POLICY_NEVER, GTK_POLICY_AUTOMATIC);
    gtk_scrolled_window_set_max_content_height(GTK_SCROLLED_WINDOW(scroll), 340);
    gtk_scrolled_window_set_propagate_natural_height(GTK_SCROLLED_WINDOW(scroll), TRUE);
    append(box, scroll);
    GtkWidget *content = gtk_box_new(GTK_ORIENTATION_VERTICAL, 0);
    gtk_scrolled_window_set_child(GTK_SCROLLED_WINDOW(scroll), content);
    append(content, label(why, "why"));
    details = gtk_grid_new();
    gtk_grid_set_column_spacing(GTK_GRID(details), 20);
    gtk_grid_set_row_spacing(GTK_GRID(details), 12);
    gtk_widget_add_css_class(details, "details");
    append(content, details);

    GtkWidget *note = label(g_str_has_suffix(title, "Preview") ? "This preview will not run a 1Password command." :
        "1Password may ask you to confirm after you allow access.", "muted");
    gtk_label_set_max_width_chars(GTK_LABEL(note), 50);
    append(box, note);
    dialog_controls(box, scroll, activation);
    gtk_box_set_homogeneous(GTK_BOX(actions), TRUE);
    GtkWidget *deny = gtk_button_new_with_label("Deny");
    GtkWidget *allow = gtk_button_new_with_label("Allow once");
    gtk_widget_add_css_class(allow, "allow");
    g_signal_connect(deny, "clicked", G_CALLBACK(clicked), GINT_TO_POINTER(-1));
    g_signal_connect(allow, "clicked", G_CALLBACK(clicked), GINT_TO_POINTER(1));
    append(actions, deny);
    append(actions, allow);
    if (!activation) gtk_window_set_focus(window, deny);
    return 1;
}

void dialog_present(void) {
    gtk_window_present(window);
    unlock_at = gtk_widget_get_sensitive(actions) ? 0 :
        g_get_monotonic_time() + 500 * G_TIME_SPAN_MILLISECOND;
}

void dialog_bell(void) {
    gboolean enabled = FALSE;
    GtkWidget *widget = GTK_WIDGET(window);
    g_object_get(gtk_widget_get_settings(widget), "gtk-enable-event-sounds", &enabled, NULL);
    if (enabled) gdk_display_beep(gtk_widget_get_display(widget));
}

int dialog_poll(int seconds) {
    if (seconds != last_second) {
        char text[32];
        g_snprintf(text, sizeof text, "%d:%02d", seconds / 60, seconds % 60);
        gtk_label_set_text(timer, text);
        if (seconds <= 10) gtk_widget_add_css_class(GTK_WIDGET(timer), "urgent");
        last_second = seconds;
    }
    for (int i = 0; i < 32 && !decision; ++i)
        if (!g_main_context_iteration(NULL, FALSE)) break;
    if (unlock_at && g_get_monotonic_time() >= unlock_at) {
        unlock_at = 0;
        gtk_widget_set_sensitive(actions, TRUE);
    }
    return decision;
}

void dialog_close(void) {
    gtk_window_destroy(window);
    window = NULL;
    gdk_display_flush(gdk_display_get_default());
}
