#include <gtk/gtk.h>

void dialog_style(const char *css);
GtkWidget *dialog_base(const char *title, const char *caller, int width, GtkWidget **subtitle);
GtkWidget *dialog_controls(GtkWidget *box, GtkWidget *scroll, const char *activation);
void dialog_finish(gboolean approved);
