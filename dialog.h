int dialog_open(const char *title, const char *caller, const char *why, const char *activation);
int queue_demo_open(const char *activation);
void dialog_row(int n, const char *name, const char *text);
void dialog_present(void);
void dialog_bell(void);
int dialog_poll(int seconds);
void dialog_close(void);
