int dialog_open(const char *title, const char *caller, const char *why);
void dialog_row(int n, const char *name, const char *text);
void dialog_present(void);
int dialog_poll(int seconds);
void dialog_close(void);
