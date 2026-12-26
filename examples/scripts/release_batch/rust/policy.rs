use semver::Version;

pub trait Check {
    fn accepted(&self) -> bool;
}

impl Check for str {
    fn accepted(&self) -> bool {
        let minimum = include_str!("minimum.txt").trim();
        Version::parse(self).unwrap() >= Version::parse(minimum).unwrap()
    }
}
