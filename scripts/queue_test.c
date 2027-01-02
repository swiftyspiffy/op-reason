// Exercise the review widgets without linking the CLI or opening a real request.
#include <string.h>
#include "../queue.c"

static void wait_for_unlock(void) {
    for (int i = 0; i < 100 && !gtk_widget_is_sensitive(allow_all); ++i) {
        g_usleep(10 * G_TIME_SPAN_MILLISECOND);
        g_assert_cmpint(dialog_poll(90), ==, 0);
    }
    g_assert_true(gtk_widget_is_sensitive(allow_all));
}

static void open_review(gboolean promote) {
    if (promote) {
        g_assert_true(dialog_open("1Password access", "Example", "Test", ""));
        dialog_present();
        g_assert_cmpint(dialog_poll(90), ==, 0);
    }
    g_assert_true(queue_open(NULL, FALSE));
    for (int i = 0; i < 3; ++i)
        queue_add("Example", "op item get", "Registry", "Example", "Fields  username", promote && i > 0);
    if (!promote) dialog_present();
    g_assert_false(gtk_widget_is_sensitive(allow_all));
    wait_for_unlock();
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
    for (int i = 0; i < count; i++)
        g_assert_cmpint(queue_allowed(i), ==, (expected[i] == 'A'));
    g_assert_false(queue_allowed(count));
    dialog_close();
}

int main(void) {
    open_review(FALSE);
    check_result(allow_all, "AAA");
    open_review(FALSE);
    check_result(deny_all, "DDD");
    open_review(TRUE);
    queue_withdraw(2);
    g_assert_false(gtk_widget_is_sensitive(rows[2].button));
    check_result(allow_all, "AAD");

    open_review(FALSE);
    int before = gtk_widget_get_height(GTK_WIDGET(list));
    queue_add("New", "op read", "Example", "Test", "", TRUE);
    g_assert_false(selected(3));
    g_assert_false(gtk_widget_is_sensitive(allow_all));
    g_signal_emit_by_name(allow_all, "clicked");
    g_assert_false(finished);
    wait_for_unlock();
    g_assert_cmpint(gtk_widget_get_height(GTK_WIDGET(list)), >=, before);
    check_result(allow_selected, "ADAD");
    return 0;
}
