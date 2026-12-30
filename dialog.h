int dialog_open(const char *title, const char *caller, const char *why,
                const char *command, const char *target, const char *project, const char *options);
int dialog_poll(int seconds);
void dialog_close(void);
