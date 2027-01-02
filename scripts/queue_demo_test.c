// Exercise the preview's private widget callbacks without linking the CLI.
#include <string.h>
#include "../queue_demo.c"

static void open_preview(void) {
    g_assert_true(queue_demo_open(NULL));
    dialog_present();
    g_assert_false(gtk_widget_is_sensitive(allow_all));
    g_usleep(510 * G_TIME_SPAN_MILLISECOND);
    g_assert_cmpint(dialog_poll(90), ==, 0);
    g_assert_true(gtk_widget_is_sensitive(allow_all));
    g_assert_false(gtk_widget_is_sensitive(allow_selected));
    gtk_toggle_button_set_active(GTK_TOGGLE_BUTTON(rows[0].button), TRUE);
    gtk_toggle_button_set_active(GTK_TOGGLE_BUTTON(rows[2].button), TRUE);
    g_assert_true(gtk_widget_is_sensitive(allow_selected));
}

static void check_result(GtkWidget *action, const char *expected) {
    g_signal_emit_by_name(action, "clicked");
    // One click must end the review without waiting for another action.
    g_assert_cmpint(dialog_poll(90), ==, (strchr(expected, 'A') ? 1 : -1));
    g_assert_cmpint(count, ==, strlen(expected));
    for (int i = 0; i < count; i++) {
        g_assert_cmpint(rows[i].allowed, ==, (expected[i] == 'A'));
    }
    dialog_close();
}

int main(void) {
    open_preview();
    check_result(allow_all, "AAA");
    open_preview();
    check_result(deny_all, "DDD");

    open_preview();
    // Advance the sample arrival without waiting six seconds.
    GtkWidget *slot = gtk_widget_get_parent(rows[count].button);
    gint64 next = 0;
    g_assert_true(arrive(slot, gtk_widget_get_frame_clock(slot), &next));
    g_assert_false(gtk_widget_is_sensitive(allow_all));
    g_signal_emit_by_name(allow_all, "clicked");
    g_assert_false(finished);
    next = 0;
    g_assert_false(arrive(slot, gtk_widget_get_frame_clock(slot), &next));
    g_assert_true(gtk_widget_is_sensitive(allow_all));
    check_result(allow_selected, "ADAD");
    return 0;
}
